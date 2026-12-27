# 单库配置

[中文参数参考](zh-CN/configuration.md) · [English](en/configuration.md)

打开时传入的参数仅影响本次使用。要将写入策略保存到当前库，请在运行时设置压缩算法或存储块时长，并显式启用持久化。未保存设置的兼容库沿用引擎默认值。遇到元数据格式版本错误，请查看[恢复说明](zh-CN/manage.md)。

## 参数和单位

- [刷盘与合并编码](zh-CN/configuration.md#compression)
- [存储块时长与采样点数](zh-CN/configuration.md#max_block_duration_ms)
- [内存表大小、数量及后台任务间隔](zh-CN/configuration.md#参数和单位)

## 示例

[Python 临时与持久设置](zh-CN/configuration.md#比较临时值和持久值) · [Go 打开、配置和写入](zh-CN/go.md) · [配置未生效时排查](zh-CN/troubleshooting.md)
