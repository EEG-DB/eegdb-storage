# 维护文档

[English](en/topics/contributing.md)

在 [zh-CN](zh-CN/README.md) 和 [en](en/README.md) 使用相同文件名。先说明任务、输入和前提，再给可独立运行的示例、预期结果、一个常见失败原因和下一步。标明时间原点、单位、区间边界、数据类型及配置生效范围。只用临时目录和合成数据。写入与查询面向应用开发者，内部文件布局和编码实验单独链接。

## 检查

在仓库根目录运行。签名来自 Python 源码和 Go 1.25 的 `go doc`。只有公开接口变更时才需要 `--update`。检查仅覆盖仓库内 Markdown 行内链接和常用标题锚点。

```bash
python3 scripts/check_docs.py --update
python3 scripts/check_docs.py
```

执行示例前[安装 wheel](zh-CN/install.md)和 NumPy。检查器比较两个语言目录的代码块，只运行一份，并运行原 Go 入门的首个程序及 Python 冻结示例。其余旧版专题页中的片段和 shell 命令不自动执行。

```bash
python3 scripts/check_docs.py --examples
```
