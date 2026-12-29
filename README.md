# GB/T 26875.3 消防传输装置只读监视连接器

本连接器通过 TCP 接收用户信息传输装置报文，发现源地址并把已绑定装置的状态上报至 ThingsPanel。适用于协议回放、接口适配和受控联调。当前验证来自人工构造报文与公开测试向量，真实消防装置兼容性需要按型号验证。

## 支持范围

|能力|当前范围|
|---|---|
|外层协议|GB/T 26875.3-2011，启动符、结束符、小端流水号与长度、累加校验|
|TCP接收|支持分段、连续多帧；应用数据最长1024字节|
|状态解析|命令2上传及命令5应答；类型1系统、2部件、21传输装置状态，支持多对象|
|数据确认|设置 `GB26875_CONFIRM_UPLOADS=true` 后确认成功接收并上报的命令2报文|
|设备发现|按收到合法报文的6字节源地址发现|
|绑定与遥测|SDK v1.1.0 ServiceAccessList读取绑定设备凭据，MQTT QoS 1上报|
|重复处理|按源、目标、命令、流水号、原始时间及应用数据去重，进程内保留24小时|
|未知类型|保留应用数据十六进制原文|

## 安装和配置

使用 Go 1.22 或兼容版本构建，或使用附带 Dockerfile 构建镜像。`device-connector.yaml` 为安装清单样例，镜像引用和平台标识应按安装环境填写。

```sh
GOMAXPROCS=2 go build -o gb26875-monitor .
CONNECTOR_SERVICE_IDENTIFIER=gb26875-monitor \
CONNECTOR_INSTANCE_ID=local \
CONNECTOR_LISTEN_ADDR=127.0.0.1:9001 \
TCP_LISTEN_ADDR=127.0.0.1:9500 ./gb26875-monitor
```

|环境变量|作用|
|---|---|
|CONNECTOR_SERVICE_IDENTIFIER|平台分配的连接器服务标识|
|CONNECTOR_INSTANCE_ID|运行实例标识|
|CONNECTOR_LISTEN_ADDR|SDK HTTP监听地址，提供 `/health` 等接口|
|TCP_LISTEN_ADDR|上游TCP监听地址，默认 `:9500`，容器网络可设 `0.0.0.0:9500`|
|THINGSPANEL_BACKEND_URL|平台后端地址|
|TP_PLUGIN_RUNTIME_TOKEN|平台托管运行身份|
|TP_MQTT_BROKER|设备遥测MQTT地址|
|GB26875_CONFIRM_UPLOADS|设为 `true` 开启数据确认，默认关闭以兼容旁路接收|

接入点凭据对象可使用 `{}`。接收端口以进程环境变量为准，表单中的监听地址和最大帧大小仅展示当前默认值，不会动态重配端口或帧上限。装置先发送报文，再在平台发现并绑定对应源地址。发现结果的 protocol_config 显式携带 remote_id。插件每条新报文读取当前接入点绑定列表，优先从 protocol_config 的 device_number 或 remote_id 匹配报文源地址；protocol_config 和 voucher 均支持对象或JSON字符串。旧绑定仅在设备号本身是6字节源地址时兼容，svc- 平台设备号不会作为上游地址。使用匹配设备的 MQTT 凭据向 `devices/telemetry` 发布。绑定缺失时不上报且允许同报文稍后重试。重复绑定同一源地址会拒绝发布。MQTT ClientID 由当前接入点的租户 ID 与已匹配设备的 `id` 生成稳定摘要，重建平台设备后随设备 ID 改变，避免继承旧设备的授权归属。摘要不含设备凭据。平台接口缺少已匹配设备的 `id` 时明确拒绝 MQTT 上报，需使用返回真实设备 ID 的平台接口。设备和接入点通知通过 SDK 的 `/api/v1/plugin/notification` 或兼容路径 `/api/v1/notify/event` 接收，成功返回确认并清理去重缓存，使绑定变更后相同报文可以重试。


## 遥测字段

|字段|含义|
|---|---|
|source、target|6字节地址的十六进制字符串，保留报文字节顺序|
|serial|业务流水号|
|action_code|命令字节|
|protocol_major、protocol_minor|协议主版本和用户版本原始值|
|device_time_raw_hex|报文发送时间原始6字节|
|app_data_hex|应用数据完整十六进制原文|
|read_only|固定true|
|transmitter_status_raw|传输装置状态字，仅在受支持的单对象状态报文存在|
|monitoring_mode|状态字bit0|
|transmitter_fire|状态字bit1|
|transmitter_fault|状态字bit2|
|status_time_raw_hex|受支持状态对象的原始6字节时间|

`status_objects` 保存每个状态对象，包含源时间原文。单对象同时保留平铺字段，兼容原采集字段。系统对象提供 `system_type`、`system_address`、`system_status_raw`。部件对象额外提供 `component_type`、`component_address_raw_hex`、`component_status_raw`、`component_description_gb18030_hex`。状态字按小端解析，部件说明保留GB18030原始字节，不猜测状态位含义。

单对象传输装置附加 `transmitter_recovery_known`、`transmitter_fire_recovered`、`transmitter_fault_recovered`、`status_order_accepted`。只有同一源地址前后成功上报的状态，且源时间严格递增，才判断火警/故障位置位到清零的恢复。首次、非法时间、同时间及乱序报文不判断恢复。恢复标记是软件观察结果，历史事件的解除关系仍需上层业务和厂商数据确认。进程重启或绑定通知清空恢复基线。未知应用数据不推断为正常状态。时间保留原始字节，不附加时区或推断日期。

## 安全和限制

TCP接收端没有内置认证或TLS，部署时应限制可访问来源并通过受控网络转发。运行身份和设备凭据由平台提供，不应写进镜像或配置仓库。

启用数据确认后，插件在平台遥测发布成功后回复命令3空应用帧；重复已成功报文再次确认。未绑定、发布失败及校验失败不确认，等待上游重试。命令5仅接收并解析，不产生查询请求；命令3、6不回确认，避免循环。非法帧关闭连接，不发送否认帧，当前不承诺完整标准接收端一致性。默认关闭确认时，需要ACK的传输装置可能重发或判定通信失败。本地无平台模式的确认只表示本地进程接收，不具备持久交付保障。

当前不支持主动查询、楼栋回路映射、厂商扩展、部件状态位语义、部件级历史故障恢复关联及断线补采。去重缓存不跨进程保存。它不能替代消防主机、救援联动或项目法定验收。

## 排障

- 发现列表为空时，核对装置能否连接TCP端口以及报文校验是否通过。HTTP健康端点和上游TCP端口分别配置。
- 发现后没有遥测时，核对平台当前绑定、运行身份、设备凭据和MQTT连接。未绑定装置仍可用于发现。
- 日志出现 `checksum mismatch` 时，核对校验范围为第3字节至应用数据末尾。长度字段仅计算应用数据，命令字节另占1字节。
- 未出现状态字段时，检查命令、类型、对象数和应用数据长度，原始应用数据仍可用于分析。

## 开发检查

```sh
go test ./...
```

## 许可证

新增独立代码使用 MIT License。依赖授权见 [NOTICE.md](NOTICE.md)，字段及工作流依据见 [PROTOCOL.md](PROTOCOL.md)。

