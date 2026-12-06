package webscan

import (
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// 扫描阶段常量（checkpoint meta 中 stageEvents[].stage 的取值）
const (
	// StageInit 引擎初始化（指纹库加载完成）
	StageInit = "init"
	// StageProbe 主机存活探测阶段（SDK finger 阶段，含基础指纹匹配）
	StageProbe = "probe"
	// StageFingerprint 指纹扫描阶段（含目录探测、漏洞指纹匹配等子步骤）
	StageFingerprint = "fingerprint"
	// StageNuclei 漏洞扫描阶段（nuclei PoC 检测）
	StageNuclei = "nuclei"
	// StageComplete 扫描完成
	StageComplete = "complete"
)

// StageEvent 单条阶段事件，随 checkpoint meta 持久化，供前端悬停展示扫描时间线
type StageEvent struct {
	Time  time.Time `json:"time"`
	Stage string    `json:"stage"`
	Label string    `json:"label"`
}

// stageTracker 记录一次扫描任务的阶段事件流。
// SDK（fingers）内部的前置阶段（存活探测/目录探测/漏洞指纹匹配）不触发指纹回调，
// 此期间任务进度完全静止；通过拦截 SDK 日志识别阶段切换，实现两件事：
//  1. 阶段事件驱动进度下限推进（存活性探测 3% → 目录探测 8% → 漏洞指纹匹配 9%）
//  2. 阶段事件写入 checkpoint meta（stageEvents 字段），前端悬停进度条可查看时间线
type stageTracker struct {
	mu      sync.Mutex
	events  []StageEvent
	serial  uint64 // 事件版本号，每次变更递增，供刷新协程判断是否有新事件
	floor   int    // 进度下限（单调递增，阶段事件驱动）
	lastIdx map[string]int
	report  func(stage, label string)
}

func newStageTracker() *stageTracker {
	return &stageTracker{lastIdx: make(map[string]int)}
}

// maxStageEvents 时间线最多保留的事件条数，防止超长扫描任务的 checkpoint 膨胀
const maxStageEvents = 30

// Record 记录一条阶段事件：同阶段去重（刷新时间戳，位置不变），并单调提升进度下限
func (t *stageTracker) Record(stage, label string, minProgress int) {
	t.mu.Lock()

	now := time.Now()
	if idx, ok := t.lastIdx[stage]; ok {
		t.events[idx].Time = now
		t.events[idx].Label = label
	} else {
		t.events = append(t.events, StageEvent{Time: now, Stage: stage, Label: label})
		t.lastIdx[stage] = len(t.events) - 1
		if len(t.events) > maxStageEvents {
			t.events = t.events[len(t.events)-maxStageEvents:]
			t.rebuildIndex()
		}
	}
	t.serial++
	if minProgress > t.floor {
		t.floor = minProgress
	}
	report := t.report
	t.mu.Unlock()
	if report != nil {
		report(stage, label)
	}
}

// SetReporter lets an agent worker publish stages without owning the task
// checkpoint. Local scans leave it nil and persist through saveCheckpoint.
func (t *stageTracker) SetReporter(report func(stage, label string)) {
	t.mu.Lock()
	t.report = report
	t.mu.Unlock()
}

func (t *stageTracker) rebuildIndex() {
	t.lastIdx = make(map[string]int, len(t.events))
	for i, ev := range t.events {
		t.lastIdx[ev.Stage] = i
	}
}

// Events 返回当前事件快照（浅拷贝，调用方可安全序列化）
func (t *stageTracker) Events() []StageEvent {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]StageEvent, len(t.events))
	copy(out, t.events)
	return out
}

// Status 返回事件版本号与进度下限，供刷新协程做变更检测
func (t *stageTracker) Status() (serial uint64, floor int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.serial, t.floor
}

// stageLogWriter 包装 fingers SDK 的日志输出：
// 逐块匹配关键日志行识别阶段切换，其余内容转发给平台日志；
// 截屏失败日志会先做合并/去重（见 rewriteScreenshotFailure），其余日志原样转发。
// 解决 SDK 前置阶段（回调未触发）期间进度条静止在初始值的问题。
//
// FIX(阶段事件失效): 原实现匹配 "Starting live detection" 等三条日志文本，
// 但 fingers SDK v0.2.6 源码中并不存在这些文本（实际是 cmd 命令行工具的输出），
// 导致 stageEvents 恒为空。现按 SDK 真实的阶段进度日志匹配：
//
//	[INF] progress stage=<stage> status=<running|done> processed=N total=M ...
//
// stage 取值（见 SDK api.go Scan 流程，deepScan 开启时依次执行）：
//
//	finger           存活探测 + 基础指纹（FingerScan，最先执行）
//	dynamic/headless 深度页面发现（discoverDynamicContextPaths，需浏览器）
//	discovered-page  发现页面指纹（scanDiscoveredPages）
//	host-token(-active) HostToken 路径探测（HostTokenPathProbe）
//	active           主动指纹扫描（ActiveFingerScan，即目录探测，最后执行）
type stageLogWriter struct {
	tracker *stageTracker
	sink    io.Writer

	// 截屏失败日志按目标去重：任务被停止/暂停时，取消会同时废掉 preflight、
	// tab、live/stopped 截图与 HTTP 兜底的 context，正在收尾的每个页面都会在
	// 毫秒级失败一次；截图浏览器上下文失效时，后续页面也会持续失败。
	// 逐条落盘只会把日志刷满。
	mu                   sync.Mutex
	screenshotFailHosts  map[string]struct{}
	screenshotSuppressed int
}

const (
	// fingers v0.3.1 之前：调用侧输出 "截屏失败: %v"，而 Capture 返回的错误
	// 又以 "截图失败: %v" 开头，同一条失败带两个中文前缀。v0.3.1 起 SDK 已去掉
	// 内层前缀，这里保留归一化，作为旧版 SDK 的兼容。
	screenshotFailMarker   = "截屏失败"
	screenshotDoublePrefix = "截屏失败: 截图失败:"
	screenshotKeepPrefix   = "截屏失败:"
	screenshotAttemptMark  = "[screenshot] attempt"
	screenshotCancelCause  = "context canceled"
	screenshotTimeoutCause = "context deadline exceeded"
)

var logURLPattern = regexp.MustCompile(`https?://[^\s"']+`)

func (w *stageLogWriter) Write(p []byte) (int, error) {
	text := string(p)
	line := strings.ToLower(text)
	switch {
	// 引擎创建完成（NewScanner 加载指纹库后立即输出），时间线首事件，进度下限 2%
	case strings.Contains(line, "fingerprint repository fingersized"):
		w.tracker.Record(StageInit, "引擎初始化 · 指纹库加载", 2)
	case strings.Contains(line, "progress stage="):
		w.recordStage(line)
	}

	for _, entry := range splitLogLines(text) {
		rewritten, keep := w.rewriteScreenshotFailure(entry)
		if !keep {
			continue
		}
		if _, err := io.WriteString(w.sink, rewritten); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// splitLogLines 按行切分且保留行尾换行符，保证未处理的日志逐字节原样转发。
func splitLogLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.SplitAfter(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// rewriteScreenshotFailure 处理 SDK 截屏失败日志：
//   - 合并 "截屏失败: 截图失败:" 双重前缀，同一条失败只保留一个中文前缀；
//   - context canceled/deadline exceeded 属于同一个全局原因（任务停止/暂停时
//     在途截图收尾，或截图浏览器上下文失效），同一目标只保留首条，其余计数后
//     在扫描结束时汇总，避免日志被同一原因刷屏。
func (w *stageLogWriter) rewriteScreenshotFailure(line string) (string, bool) {
	line = strings.Replace(line, screenshotDoublePrefix, screenshotKeepPrefix, 1)
	if !isCanceledScreenshotFailure(line) {
		return line, true
	}
	// SDK 先输出 "[screenshot] attempt N failed ..."，随后再输出
	// "<url> 截屏失败: ..."，两条是同一个失败的两份记录，只保留后者。
	if strings.Contains(strings.ToLower(line), screenshotAttemptMark) {
		w.countSuppressedScreenshotFailure()
		return "", false
	}
	if !w.claimScreenshotFailureHost(screenshotFailureHost(line)) {
		return "", false
	}
	return line, true
}

func isCanceledScreenshotFailure(line string) bool {
	lower := strings.ToLower(line)
	if !strings.Contains(lower, screenshotFailMarker) && !strings.Contains(lower, screenshotAttemptMark) {
		return false
	}
	return strings.Contains(lower, screenshotCancelCause) || strings.Contains(lower, screenshotTimeoutCause)
}

func screenshotFailureHost(line string) string {
	raw := logURLPattern.FindString(line)
	if raw == "" {
		return "unknown"
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.Host != "" {
		return parsed.Host
	}
	return raw
}

// claimScreenshotFailureHost 为首次出现的目标主机返回 true；重复目标计入抑制数并返回 false。
func (w *stageLogWriter) claimScreenshotFailureHost(host string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.screenshotFailHosts == nil {
		w.screenshotFailHosts = make(map[string]struct{})
	}
	if _, ok := w.screenshotFailHosts[host]; ok {
		w.screenshotSuppressed++
		return false
	}
	w.screenshotFailHosts[host] = struct{}{}
	return true
}

func (w *stageLogWriter) countSuppressedScreenshotFailure() {
	w.mu.Lock()
	w.screenshotSuppressed++
	w.mu.Unlock()
}

// FlushScreenshotFailures 在扫描结束时输出一条汇总，说明被抑制的重复截屏失败。
func (w *stageLogWriter) FlushScreenshotFailures() {
	w.mu.Lock()
	suppressed := w.screenshotSuppressed
	w.mu.Unlock()
	if suppressed == 0 {
		return
	}
	_, _ = fmt.Fprintf(w.sink,
		"[WRN] 已抑制 %d 条重复的截屏失败日志：同一目标只保留首条（context canceled/deadline exceeded 通常表示截图浏览器实例已失效或任务已取消）\n",
		suppressed)
}

// recordStage 解析 stage 进度日志行并记录对应阶段事件。
// 匹配顺序无冲突：stage=host-token-active 需先于 stage=host-token 判断
// （不过两者归并为同一事件，顺序实际无影响）；status=done 与 running
// 记录同一 stage 事件（Record 同 stage 去重，仅刷新时间戳为最近活动时间）。
func (w *stageLogWriter) recordStage(line string) {
	switch {
	case strings.Contains(line, "stage=finger"):
		// SDK 第一步：存活探测 + 基础指纹库匹配，进度下限 3%
		w.tracker.Record(StageProbe, "存活探测 · 基础指纹", 3)
	case strings.Contains(line, "stage=dynamic"), strings.Contains(line, "stage=headless"):
		// 深扫：浏览器加载页面发现动态路径，进度下限 5%
		w.tracker.Record(StageFingerprint+":discovery", "指纹扫描 · 深度页面发现", 5)
	case strings.Contains(line, "stage=discovered-page"):
		// 深扫：对发现的页面做指纹匹配，进度下限 6%
		w.tracker.Record(StageFingerprint+":page", "指纹扫描 · 发现页面指纹", 6)
	case strings.Contains(line, "stage=host-token"):
		// 深扫：HostToken 路径探测，进度下限 7%
		w.tracker.Record(StageFingerprint+":hosttoken", "指纹扫描 · 路径探测", 7)
	case strings.Contains(line, "stage=active"):
		// 深扫最后一步：主动目录探测（敏感路径指纹），进度下限 8%
		w.tracker.Record(StageFingerprint+":active", "指纹扫描 · 主动目录探测", 8)
	}
}
