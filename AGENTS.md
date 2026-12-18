# AGENTS.md

## Release repository sync

The `release` remote points at `github.com/qiwentaidi/Hephaestus`. Its `developer` branch is a snapshot mirror, not a branch that shares source history.

- Never merge, rebase, or push source `main` onto `release/developer`. The branch must keep starting at the imported snapshot commit and contain only curated base commits plus cherry-picked source commits added after the last sync point.
- The last synced source commit is recorded by the `developer-sync` tag in this repository. Do not hard-code a SHA in docs or scripts.
- Sync procedure:
  1. `git fetch origin --tags` and `git fetch release --prune`.
  2. `git rev-parse developer-sync^{commit}` to get the last synced source commit. Add a temporary worktree from `release/developer`.
  3. In that worktree, cherry-pick the source range after that commit: `git cherry-pick "$LAST"..main`. Resolve conflicts and run the affected backend/frontend checks.
  4. Push with `git push release HEAD:developer`; this should be a fast-forward.
  5. Move the marker to the new source head: `git tag -f -a developer-sync <new-source-head> -m "last source commit synced to release/developer"` and `git push --force origin refs/tags/developer-sync`.
  6. Remove the temporary worktree.
- Force-push `developer` only with `--force-with-lease`, and only to replace a known partial sync. Never use `--force` to make source history fit.
- Resolve `backend/pkg/version/version.go` conflicts in favor of the source version.

## Release pipeline

Web and Desktop ship from one tag and one release; see [docs/release.md](docs/release.md) for the operator runbook.

- Keep `Version` and `DesktopVersion` in `backend/pkg/version/version.go` identical; the release tag must equal both constants or the `prepare` job fails.
- Push release tags to the `release` remote only. `Hephaestus-Source` is a private repository whose Actions minutes are exhausted, so a `v*` tag pushed to `origin` starts `release` / `docker-release` runs that can never finish; the public `Hephaestus` repository is where every artifact and GitHub Release is built. Tags that no workflow matches, such as `developer-sync`, still go to `origin`.
- Build through `scripts/build.sh` and `scripts/build-desktop-release.sh` only. Do not duplicate build steps in workflow YAML; CI and local releases must stay byte-comparable and produce the same file names.
- Build Linux artifacts inside the Docker images so the published binaries keep reproducible dependencies. The desktop Linux image is Ubuntu 24.04 because Wails v3's GTK4 backend needs GTK 4.10+; the resulting floor is GTK 4.10 + WebKitGTK 6.0 (Ubuntu 24.04 / Debian 13+), while the measured glibc symbol ceiling stays GLIBC_2.34. The Web Linux build stays on golang:1.26-alpine and is static.
- Publish Web and Desktop assets into the same GitHub Release. Never reintroduce a separate desktop release repository.
- GitHub Releases are the only artifact origin built by CI. The website no longer advertises Gitee mirror links; `publish_website.py` only emits `*_mirror_url` fields when a mirror prefix is passed explicitly. If a domestic origin is introduced later, teach clients the new host in `trustedUpdateDownloadHosts` one release before any download URL points at it.

## Deployment model

Hephaestus is a single-operator, single-tenant self-hosted security testing workbench, not a multi-user or multi-tenant platform. Authentication and tokens are access controls, not tenant-isolation boundaries. Do not add tenant-level RBAC, tenant database/filesystem isolation, tenant quotas, or multi-tenant P0 requirements unless the project explicitly changes its deployment model; security reviews and plans should scope to one operator/one trust domain.

## Backend

### Scan task pause

- Persist the pause intent, cancel every active task and subtask context, and mark the parent `paused` only after all active modules acknowledge exit. If the wait expires before exit is confirmed, leave the parent in a diagnosable non-terminal state.
- At startup, finalize local and combination tasks with `pause_requested = true` as `paused` before interrupted-task recovery. Exclude them from automatic re-enqueue.
- Regression tests must cover the pause request, context cancellation, worker exit acknowledgement, final parent state, and service-restart recovery.

### Combination scan dispatch

- Dispatch each combination module as one batch work item (`ResetAgentBatchTaskItem`); never split a module into one target item per target. Per-target items made every worker reload the task fingerprint set and rescan other items' targets, so a module cost O(targets²) nuclei work.
- Worker item runs must keep their scan plan scoped to their own targets. `loadFingerprintScanContext` does this with `restrictToInputTargets`; keep it when adding new item-level executors.
- A combination module whose items all failed must finalize as `failed` (`<module>:failed` checkpoint), never as completed.

### Execution plane

- AI execution mode is selected in Settings > Execution Environment and persisted in the backend (`backend/pkg/execution`); `HEPHAESTUS_EXECUTION_MODE` can override it. Default `auto` uses the isolated executor when an executor endpoint is configured and otherwise uses local compatibility execution, so binaries without Docker keep the previous feature set. Local compatibility intentionally runs Bash, Python, YAML, background/Monitor and shell commands in the backend process with no sandbox; it also restores the previous behavior by disabling the isolated-mode security prompt tail, the local-address WebFetch wrapper and the `read_tool_output` archive budget. Never describe local mode as isolated; keep MCP host-side trust unchanged. Explicit `isolated` mode must fail closed when the executor is missing or unreachable and must never silently fall back to local.
- When `HEPHAESTUS_EXECUTOR_URL` is set, environment variables own the executor endpoint; the settings UI may still switch the execution mode to local. Keep Unix-socket/socket-session routing and the UI/API validation for executor configuration (`backend/handlers/admin/execution.go`, `backend/pkg/toolruntime/executor.go`). A checked-in test or fixture must not bypass an explicitly isolated mode.
- The executor/worker must keep no platform secret: no config volume, docker socket, host directory, `HEPHAESTUS_DB_*`/`HEPHAESTUS_JWT*`, `NET_ADMIN`, or writable rootfs. Startup checks in `backend/cmd/executor/isolation.go` enforce this. `executor-manager` is the only execution-plane component allowed to hold the Docker socket; it must never run target commands or hold platform config/DB/JWT, and its socket/proxy API must stay authenticated (`backend/cmd/executor-manager`).
- In isolated mode, each command must be confined to its own task/session root. The shared executor server may see the whole `/work` volume, while a per-task worker mounts only its scope; both must apply the per-command Landlock sandbox (`sandbox-exec` in `backend/cmd/executor/sandbox_linux.go`) before running target code; never widen that rule to the data root, another task, `/tmp`, `/run`, or a platform config path. Worker executors use `HEPHAESTUS_EXECUTOR_SINGLE_SCOPE=1` so their root equals the mounted scope; keep the shared executor's default rejection of the data root and task collection directories. Landlock-unreliable filesystems (FUSE/9p/virtiofs/OverlayFS, e.g. Docker Desktop host binds) must fail closed; task workspaces belong on a native volume.
- In isolated mode, network isolation is surgical, not offline: keep normal authorized target access (internet/LAN targets, TCP/UDP/ICMP, raw sockets; keep `NET_RAW`) and keep the host-side MCP trust policy unchanged. The executor/worker must not reach the Docker host, platform/control-plane services, or other independent task-worker networks. The web Compose puts it on its own bridge and labels platform/task networks; `deploy/executor-network/` installs the host firewall that blocks host INPUT, labelled platform/task Docker networks and metadata while leaving targets and MCP untouched. Never use `network_mode: none`; never add `NET_ADMIN` or `SYS_ADMIN` to the executor/worker. Use `docker-compose.executor-workers.yml` for per-task isolation: manager creates one worker container per task/session scope with its own PID/network namespace on the ICC-disabled executor bridge and never gives workers the Docker socket. The shared `docker-compose.executor.yml` fallback still shares a network/PID namespace and must not be described as task-isolated.
- The executor has no MCP/system-tool allowlist; it runs commands. In isolated mode system tools are gated by the backend catalog/`ToolAllowlist` and route through the executor when configured; local compatibility runs them in the backend process. Read-only platform/MCP tools (for example `nuclei_list_templates`/`nuclei_read_template` and similar directory queries) intentionally run in the backend and must not be moved into the executor; they read platform assets outside task scopes. `external_mcp_*` also runs in the backend/remote MCP server. Only MCP/platform tools that execute untrusted target artifacts or provide shell/arbitrary-filesystem capabilities are a host-side trust boundary needing separate isolation (container/VM, stripped env, task material only), not routing through the executor.
- Backend reads and writes under the shared task workspace go through `backend/pkg/safefile` (`os.Root`), so a symlink planted by the executor cannot redirect to the platform config.
- Shared executor task quotas (`backend/cmd/executor/quota.go`) are per task/session scope and monitor the process tree via `/proc`; container `mem_limit`/`cpus`/`pids_limit` remain the hard ceiling. Per-task workers use Docker hard limits (`HEPHAESTUS_EXECUTOR_WORKER_MEMORY_MB`/`CPU_CORES`/`PIDS` passed to `--memory`/`--cpus`/`--pids-limit`) and disable the in-worker `/proc` monitor to avoid double accounting. Keep the run journal and startup recovery (`cleanup.go`, `procfs_linux.go`) outside `/work` (`HEPHAESTUS_EXECUTOR_STATE_DIR`, default `/run/executor`). Recovery must only kill processes carrying this executor instance marker or a journaled process group and only delete `.tmp/run-*`; never delete task evidence or `.home`. `executor-manager` must only remove workers carrying its owner label and only its private worker socket subdirectories at startup/shutdown.

### AI Workbench

- For standalone pentest dialogue, follow [the AI Workbench design](docs/ai-workbench-design.md) and use the local ARTEX project as the behavior reference. Adapt tools, APIs, and storage to Hephaestus while preserving its authorization boundaries.
- Keep standalone dialogue free of legacy scan ordering, native-tool priority, automatic scan dispatch, API coverage queues, role templates, and keyword- or Todo-based completion gates.
- Intelligent orchestration follows [the ARTEX task engine migration design](docs/artex-task-engine-migration.md).

## Frontend

### Design approval and visual verification

- For UI, layout, theme, or interaction changes, present a visual proposal first and wait for explicit user approval before editing.
- Use Ego Lite first for screenshot, visual state, and browser flow verification. If the target page is unauthenticated in Ego Lite, hand off the task space to the user and resume after they confirm login is complete.

### Interface copy and guidance

- Let controls, short labels, placeholders, and visible states guide the user. Remove decorative badges and persistent explanations that repeat what the interface already communicates.
- Show format requirements with the relevant action. Surface validation, limits, and recovery guidance where the user needs to act. Keep essential labels and accessible names for icon-only buttons.

### Fixed table columns

- Apply `sticky right-0` to both the action header and its corresponding body cell. Layer the header above body cells and keep the fixed cell background in sync with row hover and selection. Use an opaque table surface for standard themes.
- In `DataTableWithColumns`, set the header and body styles through `headerClassName` and `className`. Keep shared table padding unchanged.
- Show `table-fixed-column-shadow-left` while a right fixed column covers scrollable content. Use `table-fixed-column-shadow-right` for left fixed columns. In raw `Table`, read horizontal overflow and scroll position from `[data-slot="table-container"]`.
- In Glass, use a blurred, translucent neutral gray or white surface that obscures the scrolled content. Keep the default and hover styles centralized in `frontend/styles/globals.css` through `--glass-table-sticky-bg` and `--glass-table-sticky-hover-bg`.

### Flame theme

- Use neutral surfaces, muted borders, amber, or Flame orange for ordinary states, including selection, active tabs and navigation, pending, progress, focus, and hover. Reserve destructive red for destructive actions, danger, and errors.
- Visually verify the affected states in Flame before finishing theme-sensitive UI changes.

### Settings

- Keep `frontend/app/(main)/settings/page.tsx` and `frontend/app/settings-window/page.tsx` in sync. Update the matching `TabsTrigger` and `TabsContent` in both shells, share tab components under `frontend/app/(main)/settings/components/`, and update `settings.tabs` in both `frontend/lib/i18n/locales/zh.ts` and `en.ts`. Verify both the in-app page and standalone desktop window.
- Keep third-party asset search keys in `ApiKeysTab.tsx`. Keep AI providers, protocols, defaults, and feature routing in `AIConfigTab.tsx`. Use `frontend/lib/api/ai-config.ts` and `backend/pkg/config/storage.go` for AI configuration. Preserve legacy single-provider compatibility alongside multi-provider storage.

### Shared conventions

- Use `fetchWithAuth` from `@/lib/api` for authenticated requests.
- Use `copyToClipboard` from `frontend/lib/clipboard.ts` for all copy actions. Keep browser capability checks and fallbacks in that module and leave user feedback with the caller.
- Use the global `react-hot-toast` provider for notifications.
- Use the shared `getStatusBadge` from `@/lib/status-badge` and `PaginationPro` for task lists.
