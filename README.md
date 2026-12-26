<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./assets/png/readme-banner-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="./assets/png/readme-banner-light.png">
    <img alt="kf — Fast, flow-preserving Kubernetes CLI" src="./assets/png/readme-banner-dark.png" width="100%">
  </picture>
</p>

# kf

**Fast, flow-preserving Kubernetes CLI with postfix action grammar.**

`kf`（`k` → `f`，双基准行最强指交替）是面向高频手敲终端工程师的下一代 Kubernetes 快捷工具（前身为 `k1s`）。它保留按 `↑` 只改末尾动词的命令行心流与管道可组合性，同时用 Go 静态单二进制 + Aggregated Discovery + 透明委派原生 `kubectl` 彻底解决老脚本在跨平台、CRD、RBAC 与误删方面的瓶颈。

## 核心特性

- **动词后置语法**：`kf <resource> [target] [action] [args...] [-- kubectl-args...]`，切动作只需按 `↑` 改末尾词。
- **纯净管道与退出码保真**：`stdout` 零 ANSI 污染；回显、告警与确认全部走 `stderr`（`-q`/`KF_QUIET=1` 可静音）；底层 `kubectl` 退出码原样透传。
- **动态 CRD 与作用域识别**：优先使用 Aggregated Discovery（`v2` → `v2beta1` → 逐组降级）+ ETag `304` + `$XDG_CACHE_HOME/kf/` 原子缓存，自动省略集群级资源的 `-n`。
- **生产级安全护栏**：四级非正则模糊匹配（精确 > 前缀 > 子串 > 子序列）；多命中一律硬拒绝（exit `3`）；高危上下文（`protectedContexts`）强制回敲完整目标名，`-y` 无法绕过。
- **三大复合工作流**：`apply`（diff + client/server dry-run 降级 + 确认）、`x`（优先 `kubectl debug --profile=sysadmin` + PSA `restricted` 提示 + legacy `nsenter` 异常清理）、`clean`（结构化 JSON 筛选异常 Pod，默认跳过 `Terminating` 并展示 `finalizers`）。
- **亚百毫秒动态补全**：支持 `bash` / `zsh` / `fish` 三段补全，带 `300ms` 硬超时并按 `APIResource.Verbs` 自动裁剪合法动作。
- **双形态兼容**：独立命令 `kf`；重命名或软链为 `kubectl-kf` 即自动以 `kubectl kf` 插件形态运行（兼容 Krew）。

## 安装

### 方式 1：Go 安装
```sh
go install github.com/bailicode/kf/cmd/kf@latest
```

### 方式 2：从源码静态构建（`CGO_ENABLED=0`）
```sh
CGO_ENABLED=0 go build -o kf ./cmd/kf
```

### 方式 3：作为 `kubectl` 插件 / Krew
将二进制软链或命名为 `kubectl-kf` 并放入 `$PATH` 即可：
```sh
ln -s "$(which kf)" /usr/local/bin/kubectl-kf
kubectl kf po
```
Krew 清单模板位于 [`krew/kf.yaml`](krew/kf.yaml)。

### 启用 Shell 补全
```sh
# Zsh
source <(kf completion zsh)

# Bash
source <(kf completion bash)

# Fish
kf completion fish | source
```

## 高频用法速查

| 场景 | 命令 | 等价原生意图 |
| :--- | :--- | :--- |
| 列表 / 宽表 / 监听 | `kf po` / `kf po w` / `kf po ww` | `kubectl get pods [-o wide \| -w]` |
| 全命名空间 | `kf -A po` | `kubectl get pods -A` |
| 详情 / YAML / JSON | `kf po api desc` / `y` / `json` | `describe` / `get -o yaml\|json` |
| 日志组合 | `kf po api logs p 50 app --since=10m` | `logs -p --tail=50 -c app --since=10m` |
| 快捷日志 | `kf po api tail` / `tailf` | `logs --tail=50` / `logs -f --tail=15` |
| 进入容器（bash→sh） | `kf exec api [container]` 或 `kf po api exec` | `exec -it [-c ...] -- /bin/bash` |
| 字面模糊过滤 | `kf po api like` | 保留表头的无正则子串过滤 |
| 对象名冲突逃生 | `kf po @wide` 或 `kf --exact po wide` | 强制按对象名解析 |
| 原生参数透传 | `kf po -- -l app=web` | `--` 后原样透传 `kubectl` |
| 只看命令不执行 | `kf --print-only -n pay po api logs p 50` | 输出等价 `kubectl` 命令 |
| 变更与工作流 | `kf apply app` / `kf x worker-1` / `kf clean` | diff+dry-run+apply / debug / clean |
| 缓存管理 | `kf cache info\|refresh\|clear` | 查看、刷新或清理 Discovery 缓存 |

## 退出码契约

| 退出码 | 含义 |
| :---: | :--- |
| `0` | 成功 |
| `1` | 通用错误 / 对象未找到（或透传 `kubectl` 的原样退出码） |
| `2` | 语法或参数错误 |
| `3` | 模糊匹配多命中中止（防误删） |
| `4` | 用户取消确认 / 高危上下文未通过校验 |
| `5` | 当前资源不支持该动作（如 `cm restart`、默认删 `node`） |

## 可选配置文件（`$XDG_CONFIG_HOME/kf/config.yaml`）

默认零配置开箱即用，完全跟随 `KUBECONFIG` current-context。如需保护生产集群或定制内网调试镜像，可按需创建：

```yaml
protectedContexts:
  - "*prod*"
  - "live-*"
debugImage: registry.local/alpine:3.20
debugNamespace: ops-debug
kubectlBin: kubectl
quiet: false
discoveryTTL: 10m
objectCacheTTL: 15s
```

常用环境变量：`KF_NS`（覆盖命名空间，与 kubeconfig 不一致时在 `stderr` 告警）、`KF_KUBECTL`、`KF_IMAGE`、`KF_PATH`、`KF_QUIET=1`、`NO_COLOR=1`。

## 版本兼容矩阵

- **一级保障（CI `kind` 矩阵）**：Kubernetes `1.28`、`1.32`、`1.36`、`1.37`（依赖 `client-go v0.38.0`，覆盖活跃窗口 `1.35`–`1.38`）。
- **降级兼容**：Kubernetes `1.24`–`1.34`（Discovery 自动协商 `v2` → `v2beta1` → 逐组发现）。
- **明确放弃**：Kubernetes `< 1.24`。
- **客户端平台**：`linux/{amd64,arm64}`、`darwin/{amd64,arm64}`、`windows/amd64`（`CGO_ENABLED=0` 静态构建）。

## 开发与验证门禁

```sh
# Windows PowerShell
pwsh -NoProfile -File scripts/check.ps1

# Linux / macOS
bash scripts/check.sh
```
