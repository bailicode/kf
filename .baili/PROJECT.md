# 项目概览：kf

## 一句话定位
面向高频手敲终端的 Kubernetes 工程师打造的下一代动词后置快捷 CLI（`github.com/bailicode/kf`），以 Go 静态单二进制 + 透明委派原生 `kubectl` 实现高效率、零锁死与生产级安全护栏。

## 核心闭环（v1 必做）
1. 动词后置资源操作：`kf <resource> [target] [action] [args]` 覆盖 `ls`/`w`/`ww`/`desc`/`yaml`/`json`/`logs`/`tail`/`tailf`/`exec`/`edit`/`restart`/`del`/`rm`/`like`，支持 `@name`/`--exact` 与 `--` 原生参数透传。
2. 动态 Discovery 与上下文对齐：Aggregated Discovery（`v2` → `v2beta1` → 逐组降级）自动发现任意 CRD 与作用域（集群级自动省 `-n`）；默认跟随 `KUBECONFIG` current-context，可选 `$XDG_CONFIG_HOME/kf/config.yaml`。
3. 安全护栏与复合工作流：四级非正则模糊匹配（读写多命中一律拒绝返回 exit `3`）、默认 `stderr` 灰字回显等价 `kubectl` 命令、高危上下文保护、`apply`/`x`/`clean` 复合工作流及 Bash/Zsh/Fish 亚百毫秒动态补全。

## 明确不做（Out of Scope）
- 不做全屏交互式 TUI（不与 `k9s` 竞争）。
- 不做 Helm / Kustomize 编排封装或 YAML 模板渲染。
- 不兼容 Kubernetes `< 1.24` 历史遗留行为（弃用 `--server-dry-run`、PSP 等）。
- 不背老 `k1s`（如 `K1S_NS`/`K1N`/`k1n`）环境变量兼容包袱。

## 护栏档位
- 当前档位：`strict`
- 升级说明：随时说“升级为完整护栏版”即可切换（确认时同样给出数字选项：`1. 立即升级 (推荐)` / `2. 暂不升级`）。

## 术语词典（统一叫法，防沟通跑偏）
| 术语 | 一句话定义 | 避免混用为 |
| :--- | :--- | :--- |
| 动词后置文法 | `kf <res> [target] [action] [args]`，按 `↑` 只改末尾词即可切换操作 | 子命令前置语法 |
| Aggregated Discovery | 优先通过 `apidiscovery.k8s.io/v2` 单次往返拉取全部 API 与 CRD 元数据并缓存 | 硬编码资源表 |
| 模糊消歧 | 四级非正则匹配（精确 > 前缀 > 子串 > 子序列），多命中硬拒绝而非取首项 | 正则 `grep -E` 匹配 |
| 透明委派 | 交互与变更命令交由宿主 `kubectl` 执行，完整继承 TTY/stdio 并透传退出码 | 全自研 `client-go` 执行器 |
| Krew 插件形态 | 同一二进制命名为 `kubectl-kf` 时自动以 `kubectl kf` 身份运行 | 独立插件代码库 |
