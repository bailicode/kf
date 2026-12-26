# 决策、变更与护栏台账

> 记录“为什么这么选”、中途变更、过夜默认假设，以及修 Bug 沉淀的永久护栏。

## 记录列表

### [2026-12-26] 立项拍板
- **护栏档位**：`strict`（原因：涉及集群删除/强删/重启/部署等破坏性操作，且面向跨平台长期维护与开源分发）
- **仓库归属**：`github.com/bailicode/kf`（遵循全局规则，所有新项目统一归属 `github.com/bailicode/`）
- **命名决策**：放弃 `k1s`（`k`→`1`→`s` 迫使左手小指跨行），定名 `kf`（`k`→`f` 双基准行最强指交替；核验 Krew 444 个官方插件与 Homebrew Core 零冲突）
- **关键选型**：
  - 混合单二进制架构：Go 1.27（`CGO_ENABLED=0`）+ `cobra` + `k8s.io/cli-runtime` 负责文法解析、Discovery 缓存、模糊消歧、安全护栏与动态补全；交互与变更命令透明委派宿主 `kubectl`。
  - 范围：v1 完整日常主力版（动词后置资源操作 + 动态 CRD + 安全模糊匹配 + `apply`/`x`/`clean` + Bash/Zsh/Fish 补全）。
  - 交互手感：纯手敲流（无论读写，模糊多命中一律拒绝返回 exit `3`）+ 默认 `stderr` 灰字回显等价 `kubectl` 命令（`-q`/`KF_QUIET=1` 可静音）。
  - 配置：零配置开箱即用，跟随 `KUBECONFIG` current-context，可选 `$XDG_CONFIG_HOME/kf/config.yaml` 配置 `protectedContexts`/`debugImage`/`debugNamespace`。
  - 分发：静态单二进制 `kf` + GoReleaser 多平台发布 + 兼容 `kubectl-kf` 插件协议（Krew）。
- **默认假设**（按最佳实践收口，后续可随时推翻）：
  - K8s 版本支持窗口：一级 CI 矩阵保障 `1.35`–`1.38` + 企业存量代表 `1.28`/`1.32`；能力探测兼容降级 `1.24`–`1.34`；明确放弃 `< 1.24`。
  - 缓存路径：遵循 `$XDG_CACHE_HOME/kf/`（无写权限退化至 `os.TempDir()`，最后退化至进程内内存）。
  - 不背老 `k1s` 环境变量（`K1S_NS`/`K1N`/`k1n` 等）兼容包袱。

### [2026-12-26] 永久护栏：T1 退出码统一与 `internal/` 禁止 `os.Exit`
- **根因**：老 `k1s` 多处吞错返回 `0` 且散落退出逻辑，后续难以单测与保真退出码。
- **新增护栏**：落地 [exitcode.go](../internal/exitcode/exitcode.go) 固定错误码契约，并在 [check.ps1](../scripts/check.ps1) / [check.sh](../scripts/check.sh) 固化静态检查（`internal/` 非测试代码禁止 `os.Exit`、`syntax`/`matcher` 禁止外部执行与 k8s 依赖、`config` 禁止反向依赖 `runner`/`workflow`）。

### [2026-12-26] 过夜默认决策（baili-dodo，T2–T7）
- **对应任务**：`T2`–`T7`
- **默认假设与理由**：
  - `T2`：默认使用自研精简 Help 文本输出并修复 `kubectl-kf --help` 子命令名截断，避免 Cobra 按空格截断 `Use` 首词。
  - `T2`：固定 `k8s.io/{apimachinery,client-go,cli-runtime}` 为 `v0.38.0` 同步版本，匹配当前 K8s 1.38 活跃窗口。
  - `T3`：Aggregated Discovery 默认 TTL `10m`，单命名空间对象缓存默认 TTL `15s`，不可写缓存目录依次退化至 `TempDir` 与进程内内存。
  - `T4`：默认 `exec` 未传 `--` 自定义命令且 `/bin/bash` 返回 `126`/`127` 时自动回退 `/bin/sh`；补全硬超时固定 `300ms`。
  - `T5`：高危上下文（`protectedContexts`）要求回敲完整目标名或传 `--confirm-target`，`-y` 不可绕过；`clean` 默认跳过 `Terminating` Pod 并打印阻塞 `finalizers`。
  - `T6`：默认调试镜像取 `alpine:3.20`（`KF_IMAGE` / `--image` / `config.yaml` 均可覆盖）；legacy `nsenter` Pod 使用 `crypto/rand` 随机名并在异常退出后执行清理。
- **待优化项（非阻断）**：`internal/app/root_test.go` 当前耗时 `~8.2s`（因测试未隔离本机不可达默认 kubeconfig 触发 2s discovery 超时），后续可在测试 `Options` 中统一注入空 `NewFetcher` 压到 `< 0.2s`。

### [2026-12-26] 永久护栏：T2–T7 防误删、纯净流与 RBAC 降级测试
- **根因**：消除老 `k1s` 的 `head -n1` 误删、正则注入、`stdout` 混入 ANSI、`get po -A` 阻断最小权限账号等系统性隐患。
- **新增护栏**：`internal/syntax/parse_test.go`、`internal/matcher/matcher_test.go`、`internal/discovery/discovery_test.go`、`internal/workflow/workflow_test.go`、`internal/completion/completion_test.go`、`internal/app/root_test.go` 已固化全部断言并纳入一键 `scripts/check`。

### [2026-12-26] T8 审计加固与发布清单落地
- **4 处加固修复**：
  - `cmd/kf/main.go` 接入 `signal.NotifyContext(..., os.Interrupt, syscall.SIGTERM)`，确保 `Ctrl-C` 中断 `legacy-nsenter` 时能触发孤儿调试 Pod 清理；
  - `internal/workflow/confirm.go` 将 `apply` 纳入常规上下文确认（可用 `-y` 跳过；高危上下文仍需回敲文件名或 `--confirm-target`）；
  - `internal/app/dispatch.go` 的 `runComplete` 新增前置全局 flag（`-n`/`--context`/`--kubeconfig`）解析，修复 `kf -n pay po <TAB>` 作用域补全；
  - `internal/app/root_test.go` 注入空 `NewFetcher` 隔离宿主机 kubeconfig，测试耗时从 `8.204s` 压至 `0.172s`。
- **新增护栏**：[manifest_test.go](../krew/manifest_test.go) 自动校验 `krew/kf.yaml` 5 平台必填字段及 `.goreleaser.yaml` / `ci.yml` / `release.yml` YAML 合法性。
- **待人类拍板**：暂未创建 `LICENSE` 文件，待确定采用 `MIT` / `Apache-2.0` / `GPL-3.0`。

### [2026-12-26] 阶段收尾快照（v1 验收完成）
- **TODO 状态**：8/8 全部完成（`[x]`），0 进行中 / 0 阻塞 / 0 遗留项。
- **终验结果**：`pwsh -NoProfile -File scripts/check.ps1` 退出码 `0`（`ALL CHECKS PASSED`），10 个测试包全部 `< 0.25s` 通过，`CGO_ENABLED=0` 静态构建与核心 CLI 链路冒烟（`--version`、`kubectl-kf --help`、`--print-only`、`__complete`、`cache info`）全部通过。
- **永久护栏**：`scripts/check.{ps1,sh}`（`gofmt` + `internal/` 禁 `os.Exit` + 包依赖边界 + `go vet` + `go test` + 静态构建）、全部 9 组 `internal/*` 测试、`krew/manifest_test.go` YAML 与字段校验。
- **待拍板事项**：开源协议 `LICENSE` 待用户确认（MIT / Apache-2.0 / GPL-3.0）；Git 提交流程与 `.gitignore` 增量更新待用户确认。

### [2026-12-26] 永久护栏：修复 `-A` 前置导致 `kubectl` 插件解析报错与 Windows CRLF 换行问题
- **根因**：首次 GitHub Actions CI（run `51941281575`）抓出两处跨平台/真集群问题：① `runner.ScopeArgs` 把子命令级 `-A` 放在 `get` 之前，触发 `kubectl` 报错 `flags cannot be placed before plugin name: --context`（4 个 `kind` 版本 100% 复现）；② Windows Runner 默认 `autocrlf=true` 将源码转为 CRLF，导致 `gofmt -l .` 失败。
- **新增护栏**：① 新增 [`.gitattributes`](../.gitattributes)（`* text=auto eol=lf`、`*.ps1 text eol=crlf`）；② 将 `-A` 全部后置到 `get`/`describe` 动词之后，并新增 `TestBuildResourceArgsAllNamespacesAfterVerb`、`TestRunCleanSummaryPlacesAllNamespacesAfterGet` 与 `kf -A po --print-only` 回归断言。

### [2026-12-26] CI 调整：macOS 改为交叉编译必验 + 手动触发实机
- **根因**：Run `51942067757` 中 6 个已执行 Job（Ubuntu/Windows + 4 个 `kind` 版本）全部通过，唯一失败项 `Guardrails (macos-latest)` 因 GitHub 托管 macOS arm64 Runner 容量受限排队 15 分钟未被分配而取消，拖红整条流水线。
- **决策**：自动 CI 保留 `ubuntu-latest` + `windows-latest` + 4 个 `kind` 版本，在 `ubuntu-latest` 强校验 `linux/arm64` 与 `darwin/{amd64,arm64}` 的 `CGO_ENABLED=0` 交叉编译；独立 `guardrails-macos` Job 仅在 `workflow_dispatch` 手动触发时运行。同时在 `.goreleaser.yaml` 开启 `prerelease: auto`。

### [2026-12-26] 品牌视觉落盘：选定「后置双楔（Postfix Wedge）」
- **选型理由**：极简 2 块原语 + `19.4` 单位 V 形负空间切槽，双关抽象 `K` 与动词后置推进 `→`，彻底避开蓝色系、K8s 六边形/舵轮与黑框 `>_` 俗套，在 `16×16` 像素格与 1-Bit 单色下锐度极佳。
- **色板**：曜石黑底 `#181B20→#0B0D10` + 信号朱橙 `#FF6B2B`（亮底 `#E04F16`）+ 冷白 `#F4F5F7` / 深墨 `#111318`。
- **落盘路径**：`assets/svg/`（5 套自包含 SVG）、`assets/png/`（`readme-logo-512.png`、`readme-banner-{dark,light}.png`）及 `README.md` 自适应 `<picture>` 顶部横幅。
