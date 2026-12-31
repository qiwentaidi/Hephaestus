# 执行面（executor）

AI 命令的执行方式由「系统设置 > 执行环境」决定，默认自动：

- **自动（默认）**：配置了 executor 端点时使用隔离执行，否则使用本地兼容执行。
- **隔离执行器**：所有 AI 命令必须使用 executor；端点缺失、认证失败或连接失败时拒绝执行，不静默回退本地。
- **本地执行（无沙箱）**：命令直接运行在 backend 进程内，恢复上个版本的运行行为，不提供隔离保护。

因此，不使用 Docker 的 Web 二进制或桌面二进制在默认配置下仍可完整工作，只是没有执行沙箱。本地模式会关闭隔离模式新增的行为层限制（`taskengine/agent/security.go` 安全提示词、WebFetch 本地地址拦截、`read_tool_output` 归档预算），并恢复后台/Monitor/shell、目标产物动态分析等旧行为；MCP 的 host-side 信任策略不变。模式保存在后端设置，`HEPHAESTUS_EXECUTION_MODE=auto|isolated|local` 可强制覆盖。设置 `HEPHAESTUS_EXECUTOR_URL` 后，执行器地址和认证由环境变量管理，界面仍可明确切换为本地模式。

随附的 Compose 通过环境变量配置了 executor，因此默认自动模式会进入隔离执行。隔离执行面有两种：

- **每任务 worker 模式（推荐）**：`docker-compose.executor-workers.yml` 启动 `executor-manager`。manager 持有 Docker socket，为每个任务/session scope 创建一个独立 executor worker 容器，再把命令代理到该容器。每个 worker 有自己的 PID/network namespace、独立 loopback 和独立容器资源上限；目标仍保留正常授权测试所需的网络访问（目标 LAN/互联网、TCP/UDP/ICMP、raw socket），但 worker 之间在专用 bridge 上关闭 ICC。manager 不执行目标命令、不持有平台配置；worker 不挂 Docker socket。
- **共享 executor 模式（兼容回退）**：`docker-compose.executor.yml` 启动一个共享 executor 容器，命令之间共享 PID/network namespace。它保留任务级 `/proc` 监视配额和启动残留回收，但没有跨任务 PID/网络隔离，适用于没有 Docker 管理权限或兼容旧部署的场景。

隔离模式下，两种执行容器都没有数据库、模型 Key、JWT 或平台配置，**目标 payload 取得命令执行属于设计内结果**；Linux 宿主的网络策略阻断执行容器对 Docker 宿主机、平台/控制面服务和其它独立 task-worker 网络的访问。MCP 仍按 host-side 信任策略处理，不迁入执行面。

隔离模式下，每个命令还在文件系统层面限制在自己的任务/会话根内：独立对话是 `data/ai-pentest/sessions/<id>`，任务引擎是 `data/ai-pentest/tasks/<id>`（worker 的 `<task>/i<n>` 也归到任务根）。共享 executor 服务进程（可信）仍能看到整个 `/work`；每任务 worker 只挂载自己 scope 的子路径（挂在相同的绝对路径），因此 worker 服务进程也只看到该任务 root。服务进程不执行目标代码；目标代码只看到当前根，不能读其它任务、`hephaestus.db`、配置、`/tmp`、`/run` 或宿主用户目录。

## 部署模型

Hephaestus 是单操作者、单租户的自托管部署，不是多用户或多租户平台。执行面的隔离边界是**任务之间、平台与执行面之间**，不是租户之间；不要求 per-tenant RBAC、租户级数据库/数据卷隔离或租户配额。登录/令牌是访问控制，不是租户隔离边界。除非项目明确变更多租户部署，安全计划不应把多租户隔离列为 P0。

## 组成

- **通信**：backend 通过 Unix socket 调 executor 或 executor-manager（`unix:///run/executor/executor.sock`，0600）。共享 executor 与每任务 worker 都在专用 bridge `executor-egress` 上（宿主 bridge 名 `heph-exec-net`，ICC 关闭），不加入 backend 的 default platform network；manager 不在 executor bridge 上。所有模式都不使用 `network_mode: none`。
- **容器限制**：共享 executor 挂 `/work` 任务卷和 socket 卷；每任务 worker 只挂 `/work` 卷中自己的任务 scope 子路径和私有 socket 子目录；两种执行容器都不挂 config、docker socket、宿主目录；`read_only`、`cap_drop: ALL` + `cap_add: NET_RAW`、`no-new-privileges`、`init`、tmpfs、pids/mem/cpu/core/nofile 上限；没有 `NET_ADMIN`/`SYS_ADMIN`。
- **executor-manager（受信控制组件）**：每任务 worker 模式新增的 manager 只挂 Docker socket、只读 `/work`（用于校验 task scope 和解析卷名）、backend socket 卷和私有 worker socket 卷；不挂平台配置，不执行目标命令，不加入 executor bridge。它使用 image 内的 `docker` CLI 创建/删除 worker，代理 `/v1/runs` 时仍要求 backend 的 socket-session 凭证。manager 持有 Docker socket，等价于宿主 root 权限，必须按受信宿主控制面保护，不能在其中运行目标代码。Compose 里另有一个只挂 executor-egress 的短命 `executor-network-bootstrap` 服务：Compose 仅在服务引用网络时创建项目网络；该服务只负责创建 bridge 后退出，不执行目标命令。
- **每任务文件系统隔离**：每条命令由 executor 的隐藏 `sandbox-exec` 模式先施加 Linux Landlock 域再 `exec`；允许的只有当前任务/会话根、系统/工具目录（`/usr`、`/bin`、`/etc` 等）、只读的 `/proc`/`/sys` 和必要设备节点。`/tmp` 不在允许列表，命令的 `HOME`/`TMPDIR` 分别是任务根下的 `.home` 和每次新建的 `.tmp/run-<随机值>`。执行器拒绝空工作目录、共享卷根目录和任务集合目录作为执行范围。Landlock 限制随 `exec` 继承且不能由命令放宽。依赖 FUSE/9p/virtiofs/OverlayFS 的工作区（例如 Docker Desktop 的宿主目录 bind，报告 `fakeowner`）上 Landlock 不可靠，executor 会 **fail closed** 并提示换到原生卷，不会以弱隔离运行。当前容器/内核需要支持 Landlock（Linux 5.13+，ABI 版本自动探测）。
- **网络隔离（宿主侧）**：executor/worker 不是离线运行，目标访问不受出口白名单/HTTP 代理限制。Linux Docker 宿主上的 `deploy/executor-network/apply.sh` 安装 `HEPH-EXEC-INPUT` 与 `HEPH-EXEC-FWD` 规则：丢弃从 executor bridge 发往宿主 INPUT 的流量、发往带 `com.hephaestus.platform=true`/`com.hephaestus.task=true` 标签的 Docker 网络、云 metadata 端点和可选 `HEPHAESTUS_EXECUTOR_BLOCKED_CIDRS` 的流量；目标网络、互联网和未打平台/任务标签的 Docker target network 保持放行。platform 默认网络在 `docker-compose.yml` 带 `com.hephaestus.platform=true`；未来独立 task-worker 网络应带 `com.hephaestus.task=true`。规则只匹配 executor bridge，不改变 host-side MCP 信任策略。宿主策略需要 Linux 宿主 root 权限，在 compose 网络创建后和宿主重启/网络重建后重新应用；Docker Desktop 不支持这种宿主防火墙，executor 自身不获取 `NET_ADMIN`/`SYS_ADMIN`。
- **启动自检**：executor 看到 `HEPHAESTUS_DB_*` / `HEPHAESTUS_JWT*` / `*_PASSWORD` / `*_SECRET` / `*_KEY` / `*_TOKEN`（自己的 executor token 除外）、`/var/lib/hephaestus`、`/var/run/docker.sock`，或工作区是宿主根的 bind mount 时，直接拒绝启动。无法从 /proc 验证只读根文件系统、除 `CAP_NET_RAW` 外无 capabilities 或 NoNewPrivs 时也会拒绝启动。工作区必须有独立挂载点，拒绝重叠挂载及工作区内的子挂载。发现常见容器运行时管理套接字、/run/secrets 或 Kubernetes 服务账号目录时拒绝启动。环境变量名检查不能识别任意命名的秘密，挂载检查不能证明所有挂载的来源。
- **每任务 worker 隔离**：manager 按任务/session scope 的 hash 创建并复用一个 worker 容器；同一 scope 的并发命令共用该 worker，不同 scope 各自有独立容器、PID/network namespace、独立 loopback 和 `/run/executor` socket 子目录。任务 A 因此看不到/影响任务 B 的进程，也不能访问 B 在 loopback 上启动的监听。worker 从 `/work` 卷只挂载该 scope 的子路径（`volume-subpath`），挂载目标和 `HEPHAESTUS_EXECUTOR_ROOT` 都是 scope 的绝对路径，并设置 `HEPHAESTUS_EXECUTOR_SINGLE_SCOPE=1`；共享 executor 不设置该模式，仍拒绝把数据根或任务集合目录作为 scope。worker 仍保留 `CAP_NET_RAW`、只读根、`no-new-privileges`、`init`、tmpfs 和 Docker 容器硬上限；容器配额由 `HEPHAESTUS_EXECUTOR_WORKER_MEMORY_MB`/`HEPHAESTUS_EXECUTOR_WORKER_CPU_CORES`/`HEPHAESTUS_EXECUTOR_WORKER_PIDS` 控制（默认 512 MiB / 1 核 / 64，0 关闭该项），worker 内 `/proc` 配额监视关闭以免与 Docker 硬上限重复。manager 默认最多保留 `HEPHAESTUS_EXECUTOR_WORKER_MAX`（16）个 worker，空闲 `HEPHAESTUS_EXECUTOR_WORKER_IDLE_SECONDS`（1800 秒）后回收；启动时按 owner label 回收上次 manager 遗留的 worker 容器和 socket 子目录。
- **共享卷读写作收敛**：backend 在 `/work` 上的读（Read/LS/Glob/Grep、nuclei 模板、transcript 恢复、APK 报告、favicon/截图/导出下载）和写（命令输出、工具输出、APK staged）统一走 `pkg/safefile` 的 `os.Root`，工作区的符号链接不能把读写引到工作区外。
- **执行限制**：超时或取消时杀掉整个进程组；executor/worker 不限制并发命令数，同时运行命令的进程数、内存和 CPU 仍受任务配额与容器硬上限约束；每任务 worker 模式下 manager 另外限制 worker 总数；隔离模式下无 executor 时 Bash、Monitor、shell、Python、YAML 命令在运行时全部 fail-closed，自动模式无 executor 时使用本地兼容执行，显式隔离模式不会回退。
- **任务资源配额（共享 executor）**：executor 按任务/session 根作用域共享一份 CPU、内存和进程配额。默认单任务 512 MiB RSS、1.0 CPU 核、64 个线程；用 `HEPHAESTUS_EXECUTOR_TASK_MEMORY_MB`、`HEPHAESTUS_EXECUTOR_TASK_CPU_CORES`、`HEPHAESTUS_EXECUTOR_TASK_PIDS` 覆盖，0 表示关闭该限额。命令环境带内部标记；监视器每 100ms 汇总同一作用域进程树的 RSS、线程数和 CPU 时间，内存或线程超限会取消并杀掉该任务的活跃命令，CPU 超过平均核数会用 SIGSTOP/SIGCONT 临时限速。超限命令返回非零退出码并在 stderr/结果中说明原因，任务证据和原始文件保留。这不是 cgroup 硬隔离，容器级 `mem_limit`/`cpus`/`pids_limit` 仍是最终上限。每任务 worker 模式使用 worker 容器的 Docker 硬配额，不依赖这个监视器。
- **不在执行面上的**：隔离模式下目标产物由模型读取/静态分析，提示词仍禁止反序列化、导入目标模块、执行目标二进制、安装目标 SDK、对未净化仓库做 git checkout；本地兼容模式恢复旧版行为，不追加这些行为层限制。

## 启用

先在「系统设置 > 执行环境」确认模式。没有 Docker/executor 时选择「自动」或「本地执行」即可使用完整功能（无沙箱）；需要隔离时选择「隔离执行器」，并配置执行器地址/认证或使用下面的 Compose。

推荐每任务 worker 模式：

```bash
docker compose -f docker-compose.yml -f docker-compose.executor-workers.yml up -d --build
```

没有 Docker socket 管理权限或需要兼容旧部署时使用共享 executor：

```bash
docker compose -f docker-compose.yml -f docker-compose.executor.yml up -d --build
```

### 从界面部署

在 Web 或桌面端打开「设置 → 执行环境」，也可以从新建智能编排的「执行器」区域进入。点击「部署隔离执行器」，复制整条命令，在运行主程序的 Linux 宿主机终端执行。请保持主程序运行。命令 15 分钟内有效，只能领取一次，请勿转发。关闭弹窗不影响安装，可重新打开查看进度。

宿主机需要 sudo、Bash、Docker Compose V2、iptables、ip、flock 和 sha256sum。原生程序使用 curl 访问本机回环地址，标准 Docker Web 使用 docker exec 在 Web 容器内领取脚本。命令先校验脚本摘要，再写入 `/etc/hephaestus-executor`，建立网络并应用防火墙策略，最后启动每任务 Worker 管理器。管理器通过 socket-session 认证且 Worker 镜像一致后，主程序自动保存连接。失败时不会写入新绑定，宿主机已安装的文件或服务可能保留。

- Linux 原生 Web 和 Linux 桌面端复用原数据目录和 `/run/hephaestus-executor`。一键部署要求主程序进程以 root 运行：worker 只保留 `NET_RAW`，需要写入后端创建的任务目录；非 root 时界面会提示权限不足，不生成部署命令。标准 Docker Web 的后端容器默认以 root 运行。
- 标准 Linux Docker Web 复用 `/var/lib/hephaestus` 卷，只把 data 子目录只读挂载到管理器的 `/work`，每个 Worker 只挂载自己的任务目录。IPC 与更新器分别使用卷中的独立目录。Web 和 Worker 不需要 Docker socket。
- 默认镜像为 `ghcr.io/qiwentaidi/hephaestus-executor:latest`。新部署要求镜像支持认证版本查询。使用新版官方镜像和 systemd 时，命令还会安装 `hephaestus-executor-update.service`，通过私有 Unix socket 管理执行器更新并在服务启动时重装网络策略。没有该服务时，重启后请重新执行 `/etc/hephaestus-executor/apply-network.sh`。
- macOS、Windows 原生后端、跨主机和自定义容器目录暂不支持该部署命令。已有远程连接和环境变量配置仍有效。解除绑定不会删除容器或数据，原自动模式会切换为隔离模式，避免解绑后静默在本机执行。环境变量接管地址或强制自动模式时无法从界面解绑。

### 手动 Compose 部署

两个 override 二选一，不要同时叠加。共享 override 做了四件事：

- 启动 `executor` 服务（无数据库、无模型 Key、无 JWT；不向它注入任何平台配置）；
- 把 `HEPHAESTUS_DATA_DIR` 指向共享卷 `/work`，backend 和 executor 看到同一份任务工作区；
- 给 backend 和 executor 挂同一个 `executor-sock` 卷，backend 通过 socket 调用；
- 给 backend 设置 `HEPHAESTUS_EXECUTOR_URL`，两个服务都使用 `HEPHAESTUS_EXECUTOR_AUTH=socket-session`。

每任务 worker override 使用同样的 backend 配置，但把 `HEPHAESTUS_EXECUTOR_URL` 指向 `executor-manager`：manager 挂 Docker socket、只读 `/work`（用于校验和定位 scope）、backend socket 卷和 `executor-worker-sock` 卷；worker 由 manager 从 `${HEPHAESTUS_EXECUTOR_IMAGE:-hephaestus-executor:local}` 镜像启动，只挂 `/work` 卷中自己的 scope 子路径（挂在相同的绝对路径）和自己的 socket 子目录。默认 Compose 的 image tag 固定为 `hephaestus-executor:local`，可用 `HEPHAESTUS_EXECUTOR_IMAGE` 覆盖。

### 认证与升级

默认 Compose 需要同时更新 backend 与 executor/executor-manager。两端都不再注入静态令牌。每次启动 executor 或 manager 都在专用 socket 卷内生成 32 字节随机值，以 0600 权限原子替换 socket 旁的 `.session` 文件。后端每次请求读取该文件，不缓存旧值。凭证不可用时请求失败，不回退到本机执行。凭证轮换期间的请求可能失败，客户端不会自动重放命令。

每任务 worker 模式下 manager 再为每个 worker 生成独立的 socket-session 凭证，只放在 manager 与 worker 共享的私有 socket 子目录；backend 只拿 manager 的凭证。manager 只支持 socket-session，不接受静态令牌。

每个 socket 目录只供一对服务使用。共享模式下 backend 只读挂载 `executor-sock`；worker 模式的 `executor-worker-sock` 只挂给 manager 和 worker，不挂给 backend 或平台容器。异常退出后，凭证文件可能保留至下次启动，旧凭证不能访问新实例。启动会清理未发布的 `.session.pending` 普通文件。该凭证在当前进程存活期间有效，没有独立的任务身份或定时过期机制。不要把它当作任务隔离措施。现有 HTTPS 和手动配置的静态令牌部署保持共享 executor 的原有认证行为，不得同时设置静态令牌和 socket-session。

已有部署从旧的 `hephaestus-data/data` 迁到 `hephaestus-work` 需要一次性复制，否则历史任务目录不可见：

```bash
docker run --rm -v hephaestus_hephaestus-data:/from -v hephaestus_hephaestus-work:/to \
  alpine sh -c 'cp -a /from/data/. /to/'
```

Compose 启动后，在 Linux Docker 宿主上还要应用网络策略（否则宿主机/平台发布的端口仍可达）：

```bash
sudo deploy/executor-network/apply.sh
```

回滚：去掉 `-f docker-compose.executor.yml` 或 `-f docker-compose.executor-workers.yml` 并取消 `HEPHAESTUS_EXECUTOR_*` 后，默认自动模式会回退到本地兼容执行（无沙箱）；如需强制隔离，请在界面选择「隔离执行器」或设置 `HEPHAESTUS_EXECUTION_MODE=isolated`。

## 并发边界

共享 executor 模式下，认证通过后直接解析请求体并执行，不再设置全局命令并发上限或返回 503 忙拒绝。请求头和 Unix socket 响应头的上限配置为 64 KiB。所有并发命令共享任务资源配额：它按任务作用域限制 CPU、内存和线程；容器级限制是最终硬上限。

每任务 worker 模式下，backend 的请求先到 manager；manager 按 scope 获取或创建 worker，worker 容器内的 executor 再执行同样的认证和 `/proc` 配额逻辑（配额监视在 worker 中关闭，改由 Docker 硬上限约束），命令并发数不设上限。manager 默认最多保留 16 个 worker，空闲 30 分钟后回收；worker 空闲回收或 manager 关闭时，其容器内所有进程随之结束。

每任务 worker 模式下，manager 无法创建或转发 worker 时返回 HTTP 503，响应体为 `{"code":"...","message":"..."}`。`code` 区分 `worker_capacity`（worker 数达到上限）、`worker_start_failed`（容器创建或启动失败）、`worker_unavailable`（转发失败）、`worker_credential_unavailable`（worker 凭证不可读）和 `manager_shutting_down`（manager 正在关闭）。backend 只识别这些固定 code 并显示对应原因，不直接回显上游正文；其他来源的 503（例如反向代理）仍只显示 HTTP 状态码。底层 Docker/socket 错误只写 manager 日志。

隔离模式下，后端的 `read_tool_output` 按原文件字节数限制并发读取。单文件最多 16 MiB，同一任务的所有 worker 合计最多 32 MiB，每个后端进程总计最多 64 MiB。每次读取至少计入 64 KiB，处理结束即释放。即使只请求一页，超过单文件限制也会拒绝读取，原始归档保留。该限制只覆盖此接口的归档输入，不包含解码产生的内存、其他工具或 executor 的资源占用。本地兼容模式不启用该归档预算。

## 临时数据的生命周期

每条命令返回时，executor/worker 通过先前打开的目录句柄删除本次 TMPDIR，包括命令失败和超时的情况。删除失败会记录日志并保留运行日志条目，留待下次启动重试。需要跨命令使用的数据应保存在任务工作目录。后端对短文本预览用完即删除临时输出文件，二进制和超长输出按原规则归档。配置了 HEPHAESTUS_DATA_DIR 时，safefile 从共享数据卷逐层校验其下的工作目录，拒绝符号链接重定向到另一任务。

executor/worker 在每条命令启动前把 run token、作用域、TMPDIR 和进程组 id 写入 `HEPHAESTUS_EXECUTOR_STATE_DIR/runs`（默认 `/run/executor/runs`，位于 socket 卷，0600），正常结束且临时目录删除成功后移除。启动时在接收请求前回收上一次残留：杀掉带当前执行器实例标记或日志中进程组 id 的进程组，删除日志记录的 `.tmp/run-*`，并扫描 `ai-pentest/tasks/*/.tmp` 与 `ai-pentest/sessions/*/.tmp`（每任务 worker 还扫描其 root 下的 `.tmp`）清理失去日志条目的 `run-*`。无法确认遗留进程退出时执行器拒绝启动。清理只删除 `.tmp/run-*` 和执行器自己的日志，不删除既有任务证据、`.home`、其它临时文件或认证令牌。

每任务 worker 模式下，worker 容器异常退出后其进程随容器一起结束；manager 启动时按 owner label 删除上次遗留的 worker 容器和 socket 子目录，正常退出时关闭所有 worker。manager 被强制终止且不再启动时，遗留 worker 容器会继续存在，可按 label 手工清理或再次启动 manager 收回。worker 内正常命令结束后故意留下的后台进程会随该 worker 容器存活，直到空闲回收、manager 关闭或下次启动回收；它们不再计入已结束命令的 `/proc` 配额。清空内部环境标记、同时脱离进程组的进程可以逃过进程树统计和启动回收。

## 明确不挡的

- **共享 executor 模式的任务间网络与 PID**：只有共享 executor 的命令共享 network namespace/loopback 和 PID namespace；任务 A 仍可连接任务 B 在同一容器 loopback 上启动的监听，并看到/影响同 UID 的任务进程。需要跨任务隔离时使用每任务 worker 模式；这里刻意没有在共享 executor 内用 user namespace 伪造 PID 隔离：进入新 user namespace 会失去对共享 network namespace 的 `CAP_NET_RAW`，同时新建 network namespace 又没有通往目标的网络路径，会破坏正常授权测试所需的 raw/SYN/UDP/ICMP 能力。
- **每任务 worker 模式的残余**：manager 持有 Docker socket，等价于宿主 root 的受信组件；manager 被攻陷即等于 Docker 宿主被攻陷，因此不能在 manager 中运行目标代码，也不能把 manager socket 暴露给不可信进程。manager 为了校验 scope 仍以只读方式看到整个 `/work`，并负责创建/删除 worker；worker 本身只挂载自己的 scope 子路径和私有 socket 子目录，不挂 Docker socket、平台配置或其它任务。同一任务内的并发命令仍共用一个 worker 容器和进程空间。worker 之间关闭 ICC 依赖 Compose 网络配置；若使用自定义网络，必须保持 ICC 关闭并满足宿主策略的 label 约定。manager 与 worker 的镜像包含 `docker` CLI，但没有 socket 时该 CLI 不能操作 Docker。
- **宿主策略未应用时**：宿主/平台/metadata 阻断依赖 `deploy/executor-network/apply.sh`；未在 Linux 宿主应用时，executor 仍能访问宿主/平台发布端口。规则需在宿主重启/网络重建后重新应用；Docker Desktop 不适用。目标网络和 MCP 不受该策略影响。
- **共享卷的服务端视图**：executor 服务进程（及 `docker exec` 进入容器的运维 shell）仍能看到整个 `/work`；目标命令只看到自己的任务根。不要用容器内的 shell 来代替对 payload 的边界验证。
- **共享 executor 模式的共享状态**：命令仍以 root 运行，共享 PID、回环网络和容器资源配额；任务配额只做进程树监视，不隔离跨任务进程信号、ptrace 或 /proc 可见性。executor 重启会回收带实例标记和日志进程组的残留，但清空标记并脱离进程组的进程、以及正常命令故意留下的后台进程不在保证内。销毁容器会保留任务卷和 socket 卷，不能视为按 Agent 销毁。每任务 worker 模式下进程、PID、loopback 和文件系统挂载边界随 worker 容器隔离，实际命令仍以 root 运行在只读根容器内。
- **不支持的文件系统**：FUSE/9p/virtiofs/OverlayFS（Docker Desktop 宿主目录 bind）上直接失败；Web 组合默认的 Docker named volume 是 ext4，可正常使用。桌面端若未来使用宿主机目录/无 Docker OS 沙箱，需要单独的隔离实现。
- **宿主侧工具**：MCP stdio server、代码审计的 `git clone`、`WebFetch` 仍在 backend 进程内，不在 executor 里。隔离模式下 WebFetch 使用本地地址拦截包装；本地兼容模式恢复旧版 WebFetch 行为。
- **平台原生 host capability**：nuclei、nuclei_list_templates、nuclei_read_template、subdomain、waybackurls、space_engine 等 native/MCP host 工具在 backend 执行，不是 YAML 命令系统工具，不经过 executor。只读模板检索/读取、目录查询这类操作有意留在 host-side，直接读取平台模板目录，不受 per-task scope/Landlock 限制；不要把这类操作迁进 executor。
- **MCP 不在 executor 白名单体系里**：`external_mcp_*` 同样由 backend 的 `mcptools`/`mcpclient` 或 remote MCP 执行，不经过 executor；只读 MCP/平台工具保持 host-side。Agent 的 `ToolAllowlist`/`Authorize` 只决定模型能调用哪些工具，不是沙箱。只有会执行目标产物、运行外部代码，或提供 shell/任意文件系统能力的 MCP/平台工具，才属于宿主侧信任边界，需要按其能力单独隔离（容器/VM、剥离环境、只给任务材料），而不是把所有 MCP 统一迁进 executor。stdio MCP 当前继承 `os.Environ()`，这一点对 code-executing MCP 尤其需要收紧。
- **桌面**：没有本地 VM/容器。默认自动模式在未配置 executor 时使用本地兼容执行（无沙箱）；需要沙箱时通过 HTTPS 或 Unix socket 连接 Linux executor/executor-manager，并在「执行环境」中选择隔离执行器。
- **共享 executor 模式的配额监视限制**：任务配额靠 `/proc` 采样而不是 cgroup；CPU 用平均核数加 SIGSTOP/SIGCONT 节流，内存按进程树 RSS 总和判定（共享页会重复计入），线程数按进程线程求和。没有每任务磁盘配额；清空内部环境标记并脱离进程组的进程可逃过统计；命令返回后仍存活的后台进程不再计入任务配额。容器级限制仍是硬上限。每任务 worker 模式使用 Docker 容器硬配额，不存在上述 `/proc` 统计逃逸。

## 验证

手工验证流程和攻击夹具见 [test/e2e/README.md](../../test/e2e/README.md)。最小检查：

```bash
# socket 存在且健康
docker compose -f docker-compose.yml -f docker-compose.executor.yml exec -T hephaestus \
  sh -c 'test -S /run/executor/executor.sock && echo socket-ok'

# executor 内没有平台秘密、配置目录或 docker socket
docker compose -f docker-compose.yml -f docker-compose.executor.yml exec -T executor \
  sh -c 'env | grep -E "HEPHAESTUS_(DB|JWT|CONFIG)|_KEY|_SECRET" || echo no-platform-secrets; \
         ls /var/lib/hephaestus 2>&1 || true; ls /var/run/docker.sock 2>&1 || true'
```

期望：socket 存在；`env` 无平台秘密；两个路径都不存在；误挂宿主根/配置目录/env 时容器拒绝启动。

每任务 worker 模式：

```bash
docker compose -f docker-compose.yml -f docker-compose.executor-workers.yml ps
docker compose -f docker-compose.yml -f docker-compose.executor-workers.yml exec -T hephaestus \
  sh -c 'test -S /run/executor/executor.sock && echo socket-ok'
# 运行一个任务命令后应能看到该 scope 的 worker，其他任务各有自己的 worker
docker ps --filter label=com.hephaestus.executor.worker=1 --format '{{.Names}} {{.Image}} {{.Status}}'
# worker 内没有平台秘密、配置目录或 docker socket
docker exec <worker-container> sh -c 'env | grep -E "HEPHAESTUS_(DB|JWT|CONFIG)|_KEY|_SECRET" || echo no-platform-secrets; \
  ls /var/lib/hephaestus 2>&1 || true; ls /var/run/docker.sock 2>&1 || true'
# 任务 A 在 127.0.0.1 启动监听后，任务 B 访问同一端口应失败（独立 network namespace）
# manager 重启后不应残留旧 worker
docker restart hephaestus-executor-manager
docker ps --filter label=com.hephaestus.executor.worker=1 --format '{{.Names}}'
```

期望：manager 为 healthy；worker 只挂任务卷和自己的 socket 子目录；worker 内看不到 Docker socket 与平台秘密；任务 A/B 的 loopback 监听互不可达；manager 重启后旧 worker 被回收。不要用 `docker exec` 进入 worker 的结果代替任务命令的证据。

网络策略（Linux 宿主）：

```bash
sudo deploy/executor-network/apply.sh
sudo iptables -S HEPH-EXEC-INPUT
sudo iptables -S HEPH-EXEC-FWD
```

期望：executor/worker 能正常访问授权目标和互联网、能执行 `nmap -sS`/UDP/ICMP；访问宿主发布的端口、平台 default 网络、其它 labelled task 网络和 `169.254.169.254` 失败。MCP 仍在 host-side，不受该规则影响。共享 executor 内的任务间 loopback 监听仍是该模式的已知残余；每任务 worker 模式应通过独立 worker 容器验证任务间 loopback 不通。

## 交付检查清单

- [ ] 已在「系统设置 > 执行环境」确认当前执行方式；无 Docker 部署已接受本地无沙箱模式
- [ ] 默认 Compose 的两个服务均启用 `socket-session`，环境中没有静态令牌，重启后拒绝旧凭证
- [ ] `HEPHAESTUS_DATA_DIR=/work`，旧数据已迁入 `hephaestus-work`
- [ ] `executor-sock` 卷已挂载，`unix:///run/executor/executor.sock` 可连通
- [ ] executor 不在 backend 的默认网桥上，也没有挂载配置目录 / docker socket / 宿主目录
- [ ] executor 使用专用 `executor-egress` bridge（`heph-exec-net`），不是 `network_mode: none`；只有 `CAP_NET_RAW`，没有 `NET_ADMIN`/`SYS_ADMIN`
- [ ] 已在 Linux 宿主应用 `deploy/executor-network/apply.sh`，宿主/平台/元数据不通，目标与 raw/UDP/ICMP 正常，MCP 未受影响
- [ ] 共享模式 `docker-compose.executor.yml` 的 executor 为 healthy；每任务 worker 模式 `executor-manager` 为 healthy
- [ ] 每任务 worker 模式下只有 `executor-manager` 挂 Docker socket；worker 只挂任务卷和自己的 socket 子目录
- [ ] 每任务 worker 模式下任务 A/B 的 PID、loopback 监听互不可见；manager 重启后旧 worker 被回收
- [ ] `env` 无平台秘密，`/var/lib/hephaestus` 与 docker.sock 不可见
- [ ] 正常任务能产出 finding，executor 日志能看到对应 run
- [ ] 工作区符号链接（favicon/transcript/output）不能读出或覆盖平台配置
- [ ] 任务 A 的命令读/写任务 B、data 根、`/tmp` 和 `/run` 都返回 `Permission denied`（Landlock per-task 边界）
- [ ] 工作区在原生卷上（Docker named volume/ext4）；若日志出现 `Landlock path isolation is unreliable on ...`，换卷后再测
- [ ] 共享 executor 模式的任务间 loopback 网络与进程可见性已按残余风险登记；需要任务间隔离的部署已使用每任务 worker 模式
- [ ] 任务配额已按部署设置；超限命令返回 `quota_exceeded`，任务证据保留
- [ ] executor 异常重启后 `HEPHAESTUS_EXECUTOR_STATE_DIR/runs` 无遗留条目、任务 `.tmp/run-*` 被回收，既有任务证据仍在

## 执行器版本与更新

Web 和桌面端都可在「设置 → 执行环境」或「设置 → 系统更新」检查执行器。已配置执行器时，应用打开后检查 GHCR 的执行器镜像索引，成功结果缓存 12 小时。「检查更新」会跳过缓存。旧服务仅返回健康状态时，托管部署从运行容器的镜像标签读取版本，其他部署显示版本未知。主程序先于镜像发布时，每分钟重新检查，直到 GHCR 发布对应版本。

- **通过界面部署** 优先使用上述独立更新服务。
- **使用 Compose overlay 的 Docker Web** 使用 [宿主机更新器](docker-deployment.md#升级)。已有安装需要重新构建并重启新版 docker-updater。保留与当前部署对应的 docker-compose.executor-workers.yml 或 docker-compose.executor.yml，项目名和目录必须匹配。旧版更新器不支持执行器管理时，可在原项目目录执行界面中的命令，自动选择运行中的共享服务或独立任务管理器。不要给 Web 容器挂 Docker socket。
- **原生 Linux** 支持内置部署命令创建的 /etc/hephaestus-executor/docker-compose.yml 和默认 Unix socket。未安装独立更新服务时，运行应用的账号须已能使用 Docker Compose V2，否则使用手动步骤。
- **自管本机 Compose（含桌面端）** 对已连接的官方镜像自动匹配本机 Docker 项目。使用现有 Unix socket 的绑定挂载，或使用回环地址的端口映射与原令牌，无需另填项目名。只接管能唯一匹配的 executor 或 executor-manager，且本地 Compose 配置必须与运行时一致。远程 Docker 上下文、缺少原部署变量或配置变动时不自动重建。
- **显式指定本机项目** 可在启动应用前设置 HEPHAESTUS_EXECUTOR_COMPOSE_DIR 为可信项目的绝对目录、HEPHAESTUS_EXECUTOR_COMPOSE_PROJECT 为项目名、HEPHAESTUS_EXECUTOR_URL 为对应 Unix socket 或 http://127.0.0.1:端口，并沿用原认证配置。此方式要求 docker-compose.yml 完整定义 executor 或 executor-manager 中的一项，包括原有卷、网络、安全限制、健康检查和认证。应用进程需能调用 docker。不要将可由任务写入的目录用作 Compose 项目。
- **远程或非托管环境** 在执行器主机按界面提示操作。使用自定义部署时，保留原有启动参数和挂载，更新 Manager 和 Worker 的镜像引用。页面会轮询连接和版本，旧服务不支持版本查询时需在主机核实。

点击更新后，宿主机按 GHCR 索引摘要拉取镜像并校验版本标签。应用等待活跃会话和命令结束，最多等待约两小时，等待期间请保持应用运行。只重建执行器服务，健康检查或连接验证失败时尝试恢复旧镜像。更新不会修改用户维护的 Compose 源文件。若要手动重新创建整个项目，请先将原配置中固定的镜像版本同步为已升级版本，避免重新部署旧镜像。
