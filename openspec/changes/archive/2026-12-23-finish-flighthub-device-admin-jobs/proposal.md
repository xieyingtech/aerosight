## Why

司空受理 RTK 标定、中继对频或项目绑定修改后，任务会一直停留在 `accepted`，操作记录无法给出结论。此变更修复 GitHub Issue #3。

## What Changes

- 为已受理任务增加结果确认期限。超过期限且结果未知时，后台将任务结案为 `blocked`，并保留司空已受理的记录。
- 项目管理员核对司空或现场结果后，可通过连接器的受控操作面板或任务 API 记录成功或失败。
- 设备操作记录显示已受理、结果待核实及人工确认的结果。本次范围是任务生命周期与结果记录。

## Capabilities

### New Capabilities

- `dji-flighthub-device-admin-results` — 设备维护任务的结案、结果确认与超时处理。

### Modified Capabilities

## Impact

沿用设备管理任务表、项目权限与单次下发契约。历史已受理任务自动纳入处理。结案数据复用现有结果字段，无需迁移。
