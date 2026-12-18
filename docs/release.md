# 发布流水线

Web 端与桌面端共用一套版本号、一套构建脚本、一次发布。改完版本号并同步到 `release/developer` 后，只需要在**发布仓库**打一个 tag。

## 版本号规则

- 版本号写在 `backend/pkg/version/version.go`，`Version` 与 `DesktopVersion` 必须相等（`go test ./pkg/version` 会失败），桌面端的 `Info.plist` / Windows 版本资源也从这个常量生成。
- tag 必须与常量完全一致：工作流的 `prepare` 作业会在发布前用 `grep -Fx` 校验，不一致直接失败。
- 版本号只能单调递增。已安装的 3.x 客户端用字符串拆段比较版本，所以从 `v3.3.5` 统一到 `v4.0.0` 是可行的，而回退到 `v0.x` 会让老用户永远收不到更新。

## 一次发版

```bash
# 1. 改版本号（两个常量），提交到 main
$EDITOR backend/pkg/version/version.go

# 2. 同步到 release/developer（步骤见 AGENTS.md 的 release repository sync）
git push release HEAD:developer
#    记下该仓库里 "chore(release): 升级版本到 vX.Y.Z" 那个提交的 sha

# 3. 写更新日志，用附注 tag 承载
cat > /tmp/notes.md <<'EOF'
v4.0.3

- 一句话说明面向用户的改动
EOF

# 4. tag 打在 release 仓库的版本提交上，并用临时名字映射推过去
git tag -a release-v4.0.3 <release 侧版本提交 sha> -F /tmp/notes.md
git push release refs/tags/release-v4.0.3:refs/tags/v4.0.3
git tag -d release-v4.0.3
```

> **不要再把 `v*` tag 推到 `origin`（Hephaestus-Source）。** 源码仓是私有库，
> Actions 额度已经耗尽，推 tag 只会触发 `release` 与 `docker-release` 两个跑不
> 起来的构建。产物和 GitHub Release 统一由公开仓库 `qiwentaidi/Hephaestus`
> 构建并发布，所以 tag 也必须落在那边。`developer-sync` 这类非 `v*` tag 仍推
> `origin`，它不匹配任何工作流的触发条件。

CI 只负责产出 Release，不再写官网记录。手动补写时 `publish_website.py` 的更新日志按这个顺序取：附注 tag 的消息 → `docs/releases/<version>.md` → 刚发布的 GitHub Release 正文 → 留空（后端保留原文），详见 [docs/releases/README.md](releases/README.md)。

## 产物清单

一个 tag 产出 10 个文件，全部挂在同一个 GitHub Release 下：

| 端 | 文件 |
| --- | --- |
| Web | `Hephaestus-windows-amd64-web.zip`、`Hephaestus-linux-{amd64,arm64}-web.zip`、`Hephaestus-darwin-{amd64,arm64}-web.zip` |
| 桌面端 | `Hephaestus-windows-amd64-desktop.zip`、`Hephaestus-linux-{amd64,arm64}-desktop.zip`、`Hephaestus-darwin-{amd64,arm64}-desktop.dmg` |
| 校验 | `SHA256SUMS` |

命名是**平台优先**：`Hephaestus-<os>-<arch>-<web|desktop>`。GitHub Release 页面按文件名排序，这样同一平台的两种产物会相邻，桌面端不会夹在 Web 的 darwin 与 linux 之间。

## 工作流结构

`.github/workflows/release.yml` 只在 `v*` tag 和手动触发时运行：

| 作业 | runner | 说明 |
| --- | --- | --- |
| `prepare` | ubuntu-24.04 | 校验 tag 格式与版本常量，输出 `version` |
| `macos` | macos-14 | Web darwin 两个 zip + 桌面端两个 dmg（签名、公证）+ 桌面端 Windows zip（mingw 交叉编译） |
| `linux` ×2 | ubuntu-24.04 / ubuntu-24.04-arm | 每台产出 Web 与桌面端各一个 zip；桌面端在 `Dockerfile.linux-cross`（Ubuntu 24.04 镜像）内构建，因为 Wails v3 的 GTK4 后端要求 GTK 4.10+ |
| `windows` | ubuntu-24.04 | Web Windows zip（`CGO_ENABLED=0` 交叉编译） |
| `publish` | ubuntu-24.04 | 复用 `publish-release.yml`：取回产物 → 拍平路径 → 校验 10 个文件名 → 写 `SHA256SUMS` → 发布 GitHub Release |

构建步骤全部复用仓库脚本，不在 YAML 里重复：

```bash
./scripts/build.sh all --platform darwin/arm64,darwin/amd64   # Web
./scripts/build-desktop-release.sh --target darwin,windows    # 桌面端
```

`docker-release.yml` 按 `v*` / `docker-v*` tag 同时构建 `ghcr.io/qiwentaidi/hephaestus` 和隔离执行器镜像 `ghcr.io/qiwentaidi/hephaestus-executor`，两者使用相同的 `$VERSION` 与 `latest` tag，均覆盖 `linux/amd64`、`linux/arm64`。executor 镜像来自 `docker/executor.Dockerfile`，同时包含 `executor` 和 `executor-manager`。

## 需要的仓库配置

公开仓 `qiwentaidi/Hephaestus`（发布仓）需要配好下面这些，因为构建和发布都发生在这里：

| 类型 | 名称 | 说明 |
| --- | --- | --- |
| Secret | `APPLE_CERTIFICATE_BASE64` 等 | macOS 签名与公证，见下 |
| Secret | `GITHUB_TOKEN` | 由 Actions 自动提供，需仓库设置里允许 `Contents: write` 与 Packages 写入（`docker-release` 推 ghcr） |

| 类型 | 名称 | 说明 |
| --- | --- | --- |
| Variable | `RELEASE_REPO` | 可选。构建仓与发布仓不同时才需要，例如额度恢复后回到源码仓构建；不设则发回当前仓库 |
| Secret | `RELEASE_TOKEN` | 可选。跨仓库发布用的 fine-grained PAT，对目标仓 `Contents: write` |


macOS 签名与公证沿用既有的一组 secret：`APPLE_CERTIFICATE_BASE64`、`APPLE_CERTIFICATE_PASSWORD`、`APPLE_SIGN_IDENTITY`、`APPLE_ID`、`APPLE_APP_SPECIFIC_PASSWORD`、`APPLE_TEAM_ID`、`APPLE_KEYCHAIN_PASSWORD`。缺省时 dmg 会做 ad-hoc 签名并在日志里给出 warning，用户首次打开会被 Gatekeeper 拦下。

## 发布与分发

- CI 产出的 10 个文件全部挂在**同一个 GitHub Release** 下，这是唯一的产物来源。
- 官网与客户端更新记录只指向 GitHub：`publish_website.py` 不再下发 `*_mirror_url`（除非显式传 `--mirror-base-*`），Gitee 链接已从官网移除并停止维护。
- CI 负责 GitHub 一侧；发布完成后 Actions 页面可以直接下载全部产物，或用 `gh release download <tag> --repo <RELEASE_REPO>`。
- 以后若要再减少上传，可在 `WEBSITE_PRIMARY_BASE` 指向新的国内源并在 `trustedUpdateDownloadHosts` 里加入该域名；白名单编译在客户端里，新域名必须比下载地址提前一个版本生效。
- **`Hephaestus-Desktop` 仓库**：`v4.0.0` 之后不再接收产物，历史 `v3.x` Release 保留但不再更新；桌面端下载统一走 `Hephaestus` 仓库。建议在该仓库 README 顶部留一句重定向说明。

## 重试与排障

- `prepare` 会跑一遍脚本离线测试（`python3 -B -m unittest discover -s scripts -p 'test_publish_*.py'`）。
- 发布环节出错时不要重新打 tag。`publish-release.yml` 支持手动指定构建 run 补跑发布，产物直接从该 run 的 artifacts 取回，不重新编译：

  ```bash
  gh workflow run publish-release.yml -R <owner>/<repo> \
    -f version=v4.0.0 -f run_id=<构建 run 的 id>
  ```
- `upload-artifact` 会按公共父目录保留相对路径（桌面端产物落在 `desktop/` 下），发布工作流会先拍平再校验，改产物路径时注意这一点。
- 只想验证构建：手动触发 `release` 工作流（`workflow_dispatch`），`publish` 作业只在 tag 构建时执行。

## 常用操作

```bash
# 只构建、不发布：Actions 里手动触发 release 工作流即可（publish 作业只在 tag 构建时运行）
# 本地产出与 CI 同名的产物
./scripts/build.sh all
./scripts/build-desktop-release.sh

# 单独补写官网记录（内部工具，不在仓库里）
python3 scripts/publish_website.py --version v4.0.1 --sha256-file SHA256SUMS \
  --changelog-file notes.md --primary-base https://github.com/qiwentaidi/Hephaestus/releases/download

# 回滚官网指向：把旧版本重新设为最新
curl -X POST "$WEBSITE_API_BASE/api/releases/<旧版本 id>/set-latest" \
  -H "Authorization: Bearer <token>"
```

## 已知限制

- Gitee 已停止作为下载源（单附件 100MB、每仓库附件总量 1GB 的免费配额本来也放不下 330MB 的版本包），官网与客户端更新记录只保留 GitHub 链接。
- 官网后端目前不保存 sha256（`POST /api/releases` 会接收但未落库），校验和只在 Release 的 `SHA256SUMS` 里。
- Web 的 Linux 产物在 `golang:1.26-alpine` 里以 `-linkmode external -extldflags '-static'` 链接，是静态二进制，不依赖发行版 glibc；桌面端 Linux 产物在 Ubuntu 24.04 镜像（`Dockerfile.linux-cross`）内动态链接，因为 Wails v3 的 GTK4 后端直接调用 GTK 4.10+ 的 `GtkFileDialog`，Debian 12 的 GTK 4.8 编不过。产物动态依赖 `libgtk-4.so.1`、`libwebkitgtk-6.0.so.4`、`libsoup-3.0.so.0`，所以桌面端的最低系统是安装了 GTK 4.10+ 与 WebKitGTK 6.0 的 Ubuntu 24.04 / Debian 13 及以上（Ubuntu 22.04、Debian 12 都不满足；需要旧系统时用 `-tags gtk3` 另出 GTK3 版本）。实测二进制的 glibc 符号上限仍是 `GLIBC_2.34`，桌面端下限由 GTK/WebKitGTK 而不是 glibc 决定。两者都必须继续在 Docker 镜像内构建，不要在 runner 上原生构建。
- 桌面端 Windows 产物用 mingw 在 macOS runner 上交叉编译，因为 `gopacket/pcap` 需要 CGO + libpcap；Windows runner 上的原生 CGO 构建需要 Npcap SDK，暂未启用。
- macOS 的 Web 二进制必须链接系统的 `/usr/lib/libpcap.A.dylib`（由 dyld 共享缓存提供）。`scripts/build.sh` 会用 `CGO_LDFLAGS=-L$(xcrun --sdk macosx --show-sdk-path)/usr/lib` 固定链接目标，并在打包前用 `otool -L` 校验；一旦链接到 `/opt/homebrew` 或 `/opt/local`，构建直接失败，避免发出在用户机器上起不来的包。
