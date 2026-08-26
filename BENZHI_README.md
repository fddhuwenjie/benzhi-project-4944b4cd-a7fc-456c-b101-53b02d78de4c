# BENZHI_README

## 项目说明
- 项目：benzhi-project-4944b4cd-a7fc-456c-b101-53b02d78de4c
- 项目用途：已完整实现极地冰芯样品从批次登记、污染基线冻结、风险评估、方案审批、实验门禁、受控测量、异常纠正到独立复核和证据封存的版本化 HTTP JSON 服务。
- Go 工具链：`golang:1.23`
- 前端工具链：无

## 项目描述
- 项目名称：极地冰芯解冻质量放行服务
- 项目介绍：为极地实验室管理冰芯样品从入库基线、解冻准备、受控实验到独立复核和证据封存的唯一质量放行流程，确保每次解冻都有可追溯的状态变化、异常处置和不可变档案。
- 项目概述：为极地实验室管理冰芯样品从入库基线、解冻准备、受控实验到独立复核和证据封存的唯一质量放行流程，确保每次解冻都有可追溯的状态变化、异常处置和不可变档案。
- 核心工作流：冰芯样品批次登记后冻结污染基线，完成风险评估、解冻方案审批、仪器与环境就绪核验、受控解冻记录、异常纠正和独立复核，最终签发放行或拒绝并封存证据。
- 对外接口：版本化 HTTP JSON API，客户端通过回环地址提交批次、门禁证据、测量结果和复核决定，并查询当前状态与封存档案摘要。

## 标准构建、运行和测试命令
进入容器后执行：
cd '/app' && GOTOOLCHAIN=local go build ./...

cd /app && GOTOOLCHAIN=local go run ./cmd/polar-thaw-api -self-check -addr=127.0.0.1:19082

cd '/app' && GOTOOLCHAIN=local go test ./...

## Docker 构建和进入容器
chmod +x build_benzhi_docker.sh

./build_benzhi_docker.sh benzhi-project-4944b4cd-a7fc-456c-b101-53b02d78de4c-amd64 linux/amd64

./build_benzhi_docker.sh benzhi-project-4944b4cd-a7fc-456c-b101-53b02d78de4c-arm64 linux/arm64

docker run -it benzhi-project-4944b4cd-a7fc-456c-b101-53b02d78de4c-amd64:latest

## 题目验证命令
1. 预期退出码 0：`go test ./...`
2. 预期退出码 0：`go run ./cmd/polar-thaw-api -self-check -addr=127.0.0.1:19082`
