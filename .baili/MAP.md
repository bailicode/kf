# 项目结构地图

> 本文件在 `init` / `scan` 创建，在目录、入口、命令发生变化时同步刷新。

## 技术栈
- 运行环境 / 语言：Go 1.27（`CGO_ENABLED=0` 静态单二进制，实测 `16.11 MB`）
- 核心框架 / 依赖：`github.com/spf13/cobra@v1.10.2`、`k8s.io/{apimachinery,client-go,cli-runtime}@v0.38.0`、`gopkg.in/yaml.v3@v3.0.1`
- 执行层：透明委派宿主 `kubectl`（继承 TTY/stdio，退出码原样透传）
- 存储：无数据库；元数据缓存走 `$XDG_CACHE_HOME/kf/`（降级 `TempDir` / 内存），可选配置走 `$XDG_CONFIG_HOME/kf/config.yaml`

## 目录职责表
| 路径 | 职责（人话） | 关键文件 |
| :--- | :--- | :--- |
| `cmd/kf/` | 唯一进程入口，调用 `internal/app.Run` 并退出 | `main.go` |
| `internal/exitcode/` | 固定退出码常量与 `CodedError` 包装（0/1/2/3/4/5） | `exitcode.go`, `exitcode_test.go` |
| `internal/syntax/` | 纯净动词后置 EBNF 解析、冲突消解（`@name`/`--exact`/`--`）、`logs` 参数与内置资源表 | `types.go`, `parse.go`, `resources.go`, `parse_test.go` |
| `internal/config/` | `KUBECONFIG` 对齐、`KF_NS` 脑裂告警、`KF_*` 覆盖与可选 `config.yaml`（含 `protectedContexts`） | `config.go`, `config_test.go` |
| `internal/discovery/` | Aggregated Discovery（`v2`→`v2beta1`→逐组降级）、ETag 304、XDG 原子缓存、CRD 消歧与单 ns `PartialObjectMetadataList` 枚举 | `types.go`, `fetcher.go`, `store.go`, `resolver.go`, `lister.go`, `discovery_test.go` |
| `internal/matcher/` | 纯净四级非正则模糊匹配（Exact > Prefix > Substring > Subsequence） | `matcher.go`, `matcher_test.go` |
| `internal/runner/` | 透明委派 `kubectl`、互斥 `-A/-n`、`stderr` 灰字命令回显、字面子串 `like` 过滤 | `runner.go`, `args.go`, `runner_test.go` |
| `internal/workflow/` | 防误删确认（多命中 exit `3`、高危上下文回敲全名）、`apply`/`x`（debug+PSA+legacy nsenter）/`clean`（JSON 分类+Terminating 保护） | `confirm.go`, `apply.go`, `nodedebug.go`, `clean.go`, `workflow_test.go` |
| `internal/completion/` | Cobra `__complete` 三段动态补全（缓存 + 300ms 硬超时 + `Verbs` 动作裁剪） | `completion.go`, `completion_test.go` |
| `internal/app/` | CLI 总装、插件名识别（`kubectl-kf`）、`cache` / `completion` / 资源与工作流调度 | `meta.go`, `root.go`, `dispatch.go`, `root_test.go` |
| `scripts/` | 跨平台一键 `strict` 门禁与 `kind` 多版本端到端测试脚本 | `check.ps1`, `check.sh`, `e2e-kind.sh` |
| `krew/` | Krew 插件清单模板与发布/CI YAML 自动化校验测试 | `kf.yaml`, `manifest_test.go` |
| `.github/workflows/` | 三平台 CI 门禁 + `kind`（1.28/1.32/1.36/1.37）矩阵 + Tag GoReleaser 发布流水线 | `ci.yml`, `release.yml` |
| `.goreleaser.yaml` | 多平台静态构建（`linux`/`darwin`/`windows` × `amd64`/`arm64`）与校验和发布配置 | `.goreleaser.yaml` |
| `assets/` | 品牌视觉资产（「后置双楔」5 套自包含 SVG + 512px 图标与 GitHub 暗/亮横幅） | `svg/*.svg`, `png/*.png` |
| `README.md` | 安装、用法速查表、退出码、可选配置、版本矩阵与开发门禁说明 | `README.md` |

## 核心链路
1. `cmd/kf/main.go` → `internal/app.Run`（识别 `kf` / `kubectl-kf` / `__complete`）→ `syntax.Parse` → `config.Resolve` → `discovery` + `matcher` → `workflow.Confirm` / 复合工作流 → `runner` 透明委派 `kubectl` 并透传退出码。

## 常用命令
- 构建静态产物：`CGO_ENABLED=0 go build -o kf ./cmd/kf`（Windows 为 `kf.exe`）
- 检查/测试门禁（Windows）：`pwsh -NoProfile -File scripts/check.ps1`
- 检查/测试门禁（Unix/CI）：`bash scripts/check.sh`
- 补全脚本：`kf completion bash|zsh|fish`
- 缓存管理：`kf cache info|refresh|clear`

## 已知约束与雷区
- `internal/` 下非测试代码**严禁**直接调用 `os.Exit`（统一返回 `exitcode.CodedError` 给 `cmd/kf/main.go`）。
- `stdout` 保持纯净、零 ANSI 污染（装饰/回显/报错/告警一律走 `stderr`），保证管道可组合。
- `internal/syntax/` 与 `internal/matcher/` 保持纯净，禁止导入 `os/exec`、`k8s.io/` 或 `internal/runner`。
- `internal/config/` 禁止导入 `internal/runner` 或 `internal/workflow`。
- 缓存与配置遵循 XDG 规范（可退化到临时目录/内存），严禁硬编码 `/var/log`。
