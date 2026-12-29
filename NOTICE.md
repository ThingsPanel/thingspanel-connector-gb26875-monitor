# 许可与来源记录

- 本目录新增实现使用 MIT License，未复制 Gateway-go 或其他协议库源码。
- ThingsPanel Go SDK `github.com/thingspanel/device-connector-sdk-go v1.1.0`，沿用 Kit 协议插件模板依赖。
- Eclipse Paho MQTT `github.com/eclipse/paho.mqtt.golang v1.5.0`，沿用 Kit 协议插件模板依赖。
- 外层帧常量依据 [GB/T 26875.3-2011 标准状态页](https://std.samr.gov.cn/gb/search/gbDetailed?id=71F772D7E31BD3A7E05397BE0A0AB82A) 与 [Go 编解码包公开 API 文档](https://pkg.go.dev/github.com/unsurper/goGB2011/codec)交叉核对。为避免猜测，还只读核对了该 GPL-3.0 包的公开编码/解码实现，确认长度端序、长度是否含动作码和校验范围。本目录没有依赖、复制或改写该包源码。
- [Gateway-go README](https://github.com/hanguoqianghan-lang/Gateway-go)声明 MIT 并列出 `gb26875` TCP Server 驱动。本次无法独立取得其源码及 LICENSE 文件，故未复用其代码，授权仍待复核。
- 复核时以 [GB/T 26875.3-2011 表1、图13、图26](https://www.chemalink.net/standard/download/5c841764f76604b4.html) 为准，命令字节独立于应用数据长度。原第三方文档的解释不作为长度依据。只解码传输装置单对象状态。

当前扩展依据和范围以 [PROTOCOL.md](PROTOCOL.md) 为准。已独立增加多对象系统/部件/传输装置状态、命令5应答接收和可选命令3确认；此前“只解码单对象”的记录属于早期范围。
