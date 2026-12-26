# 开发任务看板（纵向切片）

> 状态图例：`[ ]` 待做 · `[~]` 进行中 · `[x]` 已完成（已附 Proof，可截图项优先附最终截图）· `[!]` 阻塞需人工
> 类型图例：`自动`（可由 `/baili-dodo` 连续推进）· `需确认`（必须停下来让人类拍板）

| ID | 状态 | 任务（端到端切片） | 类型 | 来源 | 依赖 | 验收 Proof 标准 |
| :--- | :---: | :--- | :---: | :---: | :---: | :--- |
| T1 | `[x]` | 搭建一键 `scripts/check` 门禁（`check.ps1`/`check.sh` 含包边界 + `go vet` + 测试）与 `kf` 最小可跑骨架（`--version`/`help`/`kubectl-kf` 识别） | 自动 | 立项 | 无 | `scripts/check` 退出码 0；`kf --version`、`help` 与 `kubectl-kf` 形态运行正常且 `stdout` 纯净 |
| T2 | `[x]` | 核心查询与委派闭环：动词后置 EBNF 解析（`ls`/`w`/`ww`/`desc`/`yaml`/`json`/`like` + `@name`/`--exact`/`--` 透传）+ 上下文配置层（`KUBECONFIG` 对齐 + `KF_NS` 告警 + 可选 `config.yaml`）+ 委派 `kubectl`（`stderr` 灰字回显、`--print-only`、退出码透传） | 自动 | 立项 | T1 | 文法歧义单测 + 委派集成测试全绿；`stdout` 零 ANSI、exit `137` 保真、`--print-only` 等价输出 |
| T3 | `[x]` | 动态 Discovery 与 CRD 闭环：Aggregated Discovery（`v2`→`v2beta1`→逐组降级）+ `$XDG_CACHE_HOME` 缓存（只读退化）+ `kf cache refresh/clear/info` + 集群级资源自动省 `-n` | 自动 | 立项 | T2 | `httptest` 模拟 v2(ETag 304) 与 legacy(含损坏 APIService) + CRD ShortName 冲突 + 只读缓存降级全绿 |
| T4 | `[x]` | 安全模糊匹配与排障闭环：四级非正则模糊消歧（单 ns 枚举 + RBAC 403 降级透传）+ `logs`/`tail`/`tailf`（`p`/数字/容器名/原生 flag 混写）+ `exec`/`e`（`--` 分隔 + `bash`→`sh` 回退） | 自动 | 立项 | T3 | 0/1/多命中、正则字面、403 降级透传、`logs p 50`、`exec` bash→sh 回退全绿 |
| T5 | `[x]` | 写与破坏性操作防误删闭环：`edit`/`restart`/`del`/`rm` + 多命中硬拒绝（exit `3`）+ 模糊唯一命中及 `protectedContexts`（如 `*prod*`）强制确认 | 自动 | 立项 | T4 | 双匹配 `del` 必返回 exit `3` 且 `kubectl` 0 调用；高危 `*prod*` 拒绝 `-y`/`y` 须输入完整名；`cm restart` 返回 `5` |
| T6 | `[x]` | 三大运维复合工作流闭环：`apply`/`p`（`diff` 退出码 `0/1/>1` + dry-run 降级）、`x`/`node-debug`（优先 `kubectl debug --profile=sysadmin` + PSA `restricted` 识别引导 `--debug-ns` + `--legacy-nsenter` 与 `SIGINT` 孤儿清理）、`clean`/`c`（JSON 精准筛异常 Pod，`Terminating` 仅告警查 Finalizer 不暴力强删） | 自动 | 立项 | T5 | `apply` 403 降级、PSA 拦截引导 `--debug-ns`、legacy 异常清理与 `clean` 跳过 `Terminating` 全绿 |
| T7 | `[x]` | 亚百毫秒 Shell 动态补全闭环：`kf completion bash\|zsh\|fish` 与 `__complete`（资源/CRD 本地缓存、目标单 ns 短期缓存 + 300ms 硬超时、动作按 `APIResource.Verbs` 裁剪） | 自动 | 立项 | T4 | `cm`/`po`/`ev`/`deploy`/CRD 三段补全与 50ms/300ms 超时断路全绿；静态实测 `PRINT_ONLY P95=15.56ms`、`COMPLETE P95=14.88ms` |
| T8 | `[x]` | 多平台静态发布、Krew 清单与 CI 多版本验证矩阵：`.goreleaser.yaml`、`krew/kf.yaml` 模板、GitHub Actions（`check` + `kind` 1.28/1.32/1.36/1.38 + 受限 RBAC + PSA + Alpine 只读容器 + macOS 冒烟）与 `README.md` | 需确认 | 立项 | T6, T7 | 门禁全绿（10 个包全通过，`internal/app` 降至 0.172s）；Krew/GoReleaser/CI YAML 校验全通过 |

## 变更说明
- 后续中途新增任务统一追加到表格末尾（`来源` 填 `插单`），保留原有编号不重排。
- 阶段收尾（2026-12-26）：v1 全部 8/8 切片通过 `strict` 门禁终验，0 遗留项。
