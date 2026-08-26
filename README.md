# 极地冰芯解冻质量放行服务

本项目为极地实验室提供唯一、可追溯的冰芯解冻质量放行流程。服务管理冰芯批次登记与污染基线冻结、风险分级、实验方案审批、仪器与环境门禁、受控解冻观察、异常纠正、独立复核以及证据封存。所有写操作支持 `request_id` 幂等，状态变更使用 `expected_revision` 乐观并发控制，并写入可校验的 SHA-256 追加式证据链。

## 构建

```bash
go build ./cmd/polar-thaw-api
```

## 运行

```bash
go run ./cmd/polar-thaw-api -addr=127.0.0.1:19081
```

也可设置 `PORT` 为端口号，服务将监听 `127.0.0.1:<PORT>`。未显式配置时默认监听 `127.0.0.1:19081`。服务拒绝非回环监听地址。

## 测试与自检

```bash
go test ./...
go run ./cmd/polar-thaw-api -self-check -addr=127.0.0.1:19082
```

自检会启动真实 HTTP 服务，通过回环请求执行完整的登记、风险评估、方案审批、门禁、观察、独立复核与档案校验流程，然后主动退出。

## API

API 使用 `/v1` 版本前缀，JSON 写请求必须携带非空 `request_id`。除批次登记外，写请求还必须携带当前 `expected_revision`。可通过 `GET /v1/ice-core-batches/{batch_id}` 查询聚合状态，通过 `GET /v1/ice-core-batches/{batch_id}/archive` 获取封存档案及其摘要校验结果。

登记入口支持 `collection_id`、`handed_over_at`、连续 `temperature_readings` 与 `contamination_blank_control`，核验通过后返回并持久化稳定的冻结摘要。风险入口同时承载方案提交前复评；方案、门禁、观察、异常与纠正措施均保留追加式历史及派生汇总。批次查询会返回方案修订链、门禁尝试、实验时序/体积核算、隔离联锁和可直接用于最终 `reviews` 请求的复核预检清单。

封存后的所有业务写入都会返回 `invalid_state`。`archive` 和 `evidence-summary` 查询均可使用 `expected_digest` 查询参数；响应会返回实际摘要以及正文、证据链、记录数量和最终决定关联的逐项核验结果，摘要不匹配时 `verified` 为 `false`。
