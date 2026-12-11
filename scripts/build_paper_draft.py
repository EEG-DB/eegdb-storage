#!/usr/bin/env python3
"""Build the current evidence-limited Chinese manuscript from pinned pilot outputs."""

from __future__ import annotations

import csv
from pathlib import Path

from docx import Document
from docx.enum.table import WD_CELL_VERTICAL_ALIGNMENT, WD_TABLE_ALIGNMENT
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.oxml import OxmlElement
from docx.oxml.ns import qn
from docx.shared import Cm, Pt, RGBColor


ROOT = Path(__file__).resolve().parents[1]
RESULTS = ROOT / "benchmark-results"
OUTPUT = ROOT.parent / "估算载荷驱动的脑电自适应压缩编码与存储引擎_论文初稿.docx"


def rows(folder: str, filename: str) -> list[dict[str, str]]:
    with (RESULTS / folder / filename).open(newline="", encoding="utf-8") as stream:
        return list(csv.DictReader(stream))


def shade(cell, fill: str) -> None:
    tc_pr = cell._tc.get_or_add_tcPr()
    shd = OxmlElement("w:shd")
    shd.set(qn("w:fill"), fill)
    tc_pr.append(shd)


def borders(cell) -> None:
    tc_pr = cell._tc.get_or_add_tcPr()
    edges = OxmlElement("w:tcBorders")
    for side in ("top", "left", "bottom", "right"):
        edge = OxmlElement("w:" + side)
        edge.set(qn("w:val"), "single")
        edge.set(qn("w:sz"), "4")
        edge.set(qn("w:color"), "D9D9D9")
        edges.append(edge)
    tc_pr.append(edges)
    margins = OxmlElement("w:tcMar")
    for side in ("top", "left", "bottom", "right"):
        part = OxmlElement("w:" + side)
        part.set(qn("w:w"), "85")
        part.set(qn("w:type"), "dxa")
        margins.append(part)
    tc_pr.append(margins)


def add_table(doc, caption: str, heads: list[str], data: list[list[str]], widths: list[float]) -> None:
    p = doc.add_paragraph(style="Caption")
    p.add_run(caption)
    table = doc.add_table(rows=1, cols=len(heads))
    table.alignment = WD_TABLE_ALIGNMENT.CENTER
    table.autofit = False
    for i, head in enumerate(heads):
        table.columns[i].width = Cm(widths[i])
        cell = table.rows[0].cells[i]
        cell.width = Cm(widths[i])
        cell.text = head
        shade(cell, "E9EDF2")
    for ridx, values in enumerate(data):
        cells = table.add_row().cells
        for i, value in enumerate(values):
            cells[i].width = Cm(widths[i])
            cells[i].text = value
            if ridx % 2:
                shade(cells[i], "F8FAFC")
    for ridx, row in enumerate(table.rows):
        for i, cell in enumerate(row.cells):
            borders(cell)
            cell.vertical_alignment = WD_CELL_VERTICAL_ALIGNMENT.CENTER
            for para in cell.paragraphs:
                para.alignment = WD_ALIGN_PARAGRAPH.LEFT if i == 0 else WD_ALIGN_PARAGRAPH.CENTER
                para.paragraph_format.space_after = Pt(0)
                for run in para.runs:
                    run.font.size = Pt(8.5)
                    if ridx == 0:
                        run.bold = True
    doc.add_paragraph().paragraph_format.space_after = Pt(0)


def para(doc, value: str, style: str | None = None):
    p = doc.add_paragraph(style=style)
    p.add_run(value)
    return p


def heading(doc, title: str):
    doc.add_heading(title, level=1)


def equation(doc, value: str):
    p = doc.add_paragraph()
    p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    p.paragraph_format.space_before = Pt(2)
    p.paragraph_format.space_after = Pt(8)
    p.add_run(value).font.size = Pt(10)


def main() -> None:
    pilot_size = rows("paper-pilot-final-20261125", "size_results.csv")
    pilot_archive = rows("paper-pilot-final-20261125", "archive_results.csv")
    shared = rows("paper-all-systems-20261125", "shared_query_results.csv")
    estimate = rows("paper-estimate-integrated-20261125", "estimate_results.csv")
    labels = {
        "close_eyes_ch8_1000hz_ND8_1": "闭眼",
        "dance_ch8_1000hz_ND8_1": "舞蹈",
        "poetry_ch8_1000hz_ND8_2": "诗歌",
    }
    size_data = []
    for name, label in labels.items():
        zstd = next(r for r in pilot_size if r["dataset"] == name and r["method"] == "standalone-zstd-full-edf")
        edb = next(r for r in pilot_size if r["dataset"] == name and r["method"] == "eegdb-1min-blocks" and r["mode"] == "best")
        size_data.append([label, f'{int(zstd["source_B"]):,}', f'{int(zstd["compressed_bytes"]):,}',
                          f'{int(edb["compressed_bytes"]):,}', f'{float(edb["ratio_of_original_percent"]):.2f}%'])

    doc = Document()
    sec = doc.sections[0]
    sec.page_width = Cm(21.0)
    sec.page_height = Cm(29.7)
    sec.top_margin = Cm(2.3)
    sec.bottom_margin = Cm(2.2)
    sec.left_margin = Cm(2.4)
    sec.right_margin = Cm(2.4)
    sec.header_distance = Cm(1.1)
    sec.footer_distance = Cm(1.1)
    styles = doc.styles
    for style_name in ("Normal", "Title", "Heading 1", "Heading 2", "Caption"):
        style = styles[style_name]
        style.font.name = "Noto Serif CJK SC"
        style._element.rPr.rFonts.set(qn("w:eastAsia"), "Noto Serif CJK SC")
        style.font.color.rgb = RGBColor(0, 0, 0)
    styles["Normal"].font.size = Pt(10.5)
    styles["Normal"].paragraph_format.line_spacing = 1.35
    styles["Normal"].paragraph_format.space_after = Pt(7)
    styles["Title"].font.size = Pt(17)
    styles["Title"].font.bold = True
    styles["Title"].paragraph_format.space_after = Pt(15)
    title_ppr = styles["Title"]._element.get_or_add_pPr()
    for border in title_ppr.findall(qn("w:pBdr")):
        title_ppr.remove(border)
    styles["Heading 1"].font.size = Pt(12)
    styles["Heading 1"].font.bold = True
    styles["Heading 1"].paragraph_format.space_before = Pt(14)
    styles["Heading 1"].paragraph_format.space_after = Pt(7)
    styles["Heading 2"].font.size = Pt(10.5)
    styles["Heading 2"].font.bold = True
    styles["Caption"].font.size = Pt(9)
    styles["Caption"].paragraph_format.space_before = Pt(7)
    styles["Caption"].paragraph_format.space_after = Pt(5)

    title = doc.add_paragraph(style="Title")
    title.alignment = WD_ALIGN_PARAGRAPH.CENTER
    title.add_run("估算载荷驱动的脑电自适应压缩编码与存储引擎")
    p = doc.add_paragraph()
    p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    p.add_run("基于现有 EDF 记录的系统设计与预实验").italic = True
    p.paragraph_format.space_after = Pt(15)

    para(doc, "摘要  脑电信号具有多通道、连续采样和频繁区间读取的特点。通用文件压缩可降低归档空间，但不直接提供按通道与样本索引定位；通用时序数据库具备查询能力，其行、时间戳和索引组织开销又与脑电原始整数样本的组织方式不同。本文研究一种估算载荷驱动的无损自适应编码与本地存储引擎：从有界成本的信号画像估计候选编码的压缩字节数，结合模式约束选择试编码候选，复用稳定通道的历史赢家，再将结果写入带索引的不可变 EDB 文件。基于三份现有同系列 8 通道记录的预实验，60 秒物理窗口 EDB 文件占原 EDF 文件的 31.85%—33.34%，整文件 Zstd 3 级占 64.97%—66.19%；三份记录均通过无损回读。对其中一份记录，在 30 秒窗口的 40 个通道块中，18 个可比探索块的估算绝对相对误差 P95 为 1.74%（balanced）与 1.85%（smallest）。本文还给出 HDF5、TimescaleDB 与 InfluxDB 3 Core 的可复现适配器及同一查询清单。现有记录来源单一、每份仅运行一次，且跨系统计时边界不一致，故这些结果用于验证设计和实验流程，尚不足以支持跨系统性能优越性的统计结论。")
    para(doc, "关键词  脑电存储；无损压缩；载荷估算；自适应编码；区间查询；时序数据库")

    heading(doc, "1 引言")
    para(doc, "EDF/EDF+ 是生理信号交换中常用的文件格式；EDF+ 还定义了注释与事件表达[1]。研究和分析流程往往需要反复读取某个通道的短时间区间，因而需要同时关注归档字节数、解码跨度和按索引定位成本。HDF5 支持分块和独立滤波压缩[2]；TimescaleDB 将时序行按时间分块并可转为压缩列式组织[3]；InfluxDB 3 Core 使用 WAL 与 Parquet 持久化路径[4]。这些系统可处理脑电数据，但其通用抽象与原始数字样本之间存在额外的布局选择。")
    para(doc, "本文的研究问题是：在保持原始数字采样逐点无损的条件下，如何以有限的候选试编码成本选择适合当前窗口的编码，并保留短区间随机读取能力？本文给出编码选择与存储文件的协同设计、可复用的实验脚本，以及针对现有记录的预实验。结论限定为当前实现与样本；算法选择收益、跨来源泛化和数据库端到端优势仍需进一步证实。")

    heading(doc, "2 相关存储方式与研究定位")
    para(doc, "EDF 保存信号头和按数据记录排列的采样，适合交换与原始记录留存[1]。整文件 Zstd 适合作为归档压缩基线，但单通道短区间读取通常需要额外的外部索引或更大范围解压。HDF5 的分块数据集允许只处理命中块；块大小会同时影响压缩率与查询解码量[2]。本文采用每通道一个数据集、Gzip 4 与 Shuffle 的原始信号 HDF5 基线；它不是 NWB 文件，未纳入 EDF 注释。")
    para(doc, "时序数据库基线将每个采样映射为可查询记录。TimescaleDB 以 channel_id、sample_index、value 建表，分别测普通行与按通道分组、按样本索引排序的压缩模式；压缩配置与其文档中的 segmentby、orderby 机制一致[3]。InfluxDB 3 Core 将通道作为标签、数字采样作为整数字段，按采样率将索引转换为纳秒时间戳；其默认 WAL 状态与显式加快快照后的 Parquet 状态分开报告[4,5]。本文比较的是具体基线配置，不能代表这些系统所有可调优配置。")

    heading(doc, "3 系统设计")
    doc.add_heading("3.1 分层数据路径与设计目标", level=2)
    para(doc, "完整引擎分为编码层与存储层。编码层接收带通道号、采样率和数据类型的连续整数样本，返回算法号与无损 payload；存储层负责 WAL、内存可见性、文件发布、索引和合并。其逻辑数据路径为“采样批次 → WAL 与 MemTable → 按时间窗口构建 EDB → SQLite 发布文件引用 → 按通道与样本索引读取”。这一分层使候选算法的估算对象限定为 payload 字节，而归档压缩率另包含 EDB 目录、块头、索引和文件尾等成本。")

    doc.add_heading("3.2 有界信号画像与载荷估算", level=2)
    para(doc, "对于通道窗口 x[0:n)，令 n 为样本数、w 为每个原始样本字节数（INT16 为 2，INT24 为 3）。选择器在最多 32 个分散窗口中读取有界数量的相邻差分：fast 为 384 次、balanced 初次为 768 次、完整画像上限为 2048 次；balanced 在画像存在明显不确定性时可加密采样。画像包含数值范围位宽、一阶与二阶差分的最大值及 P90 位宽、局部分区位宽、零差分与重复比例，以及对预测残差的 Rice 码长近似。画像只扫描采样值，不执行各候选编码器。")
    para(doc, "原始候选的预测值是精确的 B_raw = n×w。对其他候选，将估计的每样本码长与固定结构开销相加。以预测 Rice 为例，令 p 为分区数、b_R 为画像估计的残差平均码长（位/样本），则当前实现采用下式，其中每个分区另含样本起点等元数据：")
    equation(doc, "B_Rice = 16 + p(12 + w) + ⌈(n − p)b_R / 8⌉。")
    para(doc, "LPC-Rice 使用编码器预规划的分区数 p，并以二阶预测作为估算先验；系数与预热样本的结构成本按每分区 24 字节计，残差位数乘 0.92 的经验修正。下式只用于候选排序，实际 LPC 阶数、分区合并和 payload 字节数由真正编码确定：")
    equation(doc, "B_LPC ≈ 16 + 24p + ⌈0.92(n − 2p)b_R / 8⌉。")
    para(doc, "Delta 位打包则由分区差分位宽与分区头计算，容器编码和自适应帧另计帧头及数据开销。候选须先通过长度、数据类型与原始字节预算过滤。fast 仅保留轻量候选；balanced、smallest 才纳入更昂贵的预测、LPC 或容器候选。估算值不包含文件索引，因而不能直接解释 EDB 与 EDF 的总文件大小差异。")
    para(doc, "每次探索后，选择器用实际编码大小对同一算法的估算进行在线校准。令 s_a 为算法 a 的千分比缩放因子，初值为 1000；将实际大小与未校准估算之比截断至 [250,4000] 千分比，随后以旧值权重 3/4、新观测权重 1/4 更新。下一窗口按 B′_a = round(B_a·s_a/1000) 排序。校准仅更新实际试编码的算法，不需要预先对全部候选执行穷举。")

    doc.add_heading("3.3 候选复核 回退与选择复用", level=2)
    para(doc, "算法 1 给出单通道块的决策过程。① 以通道、数据类型、块样本数和采样率构造复用键，提取本块画像；② 若已有选择且画像未漂移、周期审计尚未到期，则按缓存的算法及可能的 LPC 规划编码，并以原始和轻量 Delta 基线检查结果；③ 否则估算所有合格候选，按模式排序，先实际编码首选；④ 当次选预测值距首选不超过 10%、首选实际字节数偏离预测至少 25%，或首选不小于原始字节数时，再实际编码挑战者；LPC 首选还额外保留 Delta 挑战者；⑤ 依据实际大小与模式成本约束确定最终算法，保存结果与下一次审计位置。")
    para(doc, "balanced 模式将算法成本离散为等级。若更昂贵候选的成本等级增加 Δc，只有预计或实测节省字节满足下式时才升级；smallest 在已试编码候选中取较小的实际 payload。原始编码始终提供无压缩回退，避免压缩后比原始样本更大。")
    equation(doc, "B_current − B_candidate ≥ 32Δc + 0.01 B_current Δc。")
    para(doc, "复用缓存保留历史画像、实际赢家、估算校准因子和审计计数。若画像位宽、零差分率、Rice 成本等超出代码中的漂移阈值，即重新探索；否则按赢家与次选的字节差距决定审计间隔，差距越小越早复核。单通道 balanced 的审计间隔上限为 64 次使用，另加由键确定的小幅抖动。复用减少候选试编码次数，但仍需执行所选算法并校验轻量回退。本文误差统计仅覆盖实际探索且计划算法与最终算法一致的块，不能表示所有候选的排序正确率。")

    doc.add_heading("3.4 写入 持久化与故障恢复", level=2)
    para(doc, "嵌入式数据库目录包含 meta、wal 和 sstables 三部分。Study、通道、事件及 SSTable 文件引用由 SQLite 保存；连续样本批次先写带顺序号的 WAL，再进入对应 Study 的活动 MemTable。MemTable 达到阈值或显式 Flush 时轮换为不可变代，后台将其按物理时间窗口写成 EDB。文件完成索引、文件尾与头部回填并同步后，数据库通过元数据事务发布新的 SSTable 引用；发布成功后才安全移除相应 MemTable 代并推进 WAL checkpoint。重启时根据 checkpoint 回放尚未发布的 WAL 记录。")
    para(doc, "compaction 对同一 Study 的目标文件进行合并，生成新 EDB 后原子替换元数据引用；旧文件延迟回收，活动读取由文件读锁保护。普通查询读取当前内存代与已发布文件并按写入代次合并，同一样本索引采用较新的写入值。单次普通查询不构成跨通道快照；需要跨通道一致视图时，调用显式快照接口。上述写入、恢复和合并属于完整引擎设计，不能由仅生成单个 EDB 文件的预实验直接证明其端到端性能。")

    doc.add_heading("3.5 EDB 文件布局与范围查询", level=2)
    para(doc, "一个 EDB 文件由 64 字节版本化文件头、每通道 256 字节目录、多个物理块、块索引、通道索引及 32 字节文件尾组成。块以相对 Study 起点的时间窗口组织，32 字节块头记录窗口起点、时长、块内 chunk 数与块大小；每个通道块有 24 字节头，记录通道号、数据类型、压缩算法、样本数、压缩/原始字节数和窗口内样本偏移。块索引每项 32 字节，保存样本索引边界、文件偏移与块大小；通道索引每项 48 字节，保存通道覆盖范围和统计量。头部、物理块与通道块具有相应校验字段。")
    para(doc, "读取请求采用半开区间 [start,end)。引擎先用 SQLite 文件引用筛选可能命中的 SSTable，再用目标通道采样率与时间窗口序号，或安全的样本索引上下界，二分确定候选物理块；读取块后依通道位图跳过无关通道，验证块和命中通道块的校验值，最后只返回请求样本。若块内编码支持分段范围解码，可把实际解码跨度缩至独立分区；物理窗口时长并不等于每个独立编码分区的时长。跨文件结果还需与 MemTable 合并。当前 60 秒固定窗口和 30 秒自动窗口基准分别对应两次不同的 EDB 运行，不应混成同一空间与延迟结果。")

    heading(doc, "4 实验方法")
    para(doc, "实验在同一台 AMD Ryzen 7 6800U、16 逻辑 CPU、约 12.8 GiB 内存、ext4/NVMe 主机上执行，GOMAXPROCS 设为 4；CPU governor 为 powersave。三份本地记录分别为闭眼、舞蹈和诗歌，均为 8 通道、1000 Hz、24 位数字采样，时长分别为 135、252、219 秒；文件扩展名为 .edf，头部含 BioSemi 标记，实验按 3 字节有符号采样解析。当前清单未提供可核验的公开来源，因此仅称为现有记录。每份记录在三文件压缩预实验中独立运行一次。输入哈希、代码状态和原始日志由脚本保存。")
    para(doc, "文件层比较原 EDF、整文件 Zstd 3 级与 60 秒 EDB；字节比例均以完整原 EDF 文件为分母。另以原始数字样本字节为分母报告自动窗口 EDB 文件。单文件扩展实验以同一随机种子生成按通道与样本索引定义的查询清单，附每个区间的 SHA-256；对 HDF5、EDB、TimescaleDB 与 InfluxDB 逐样本验证。当前各实现分别经 Go 直接读取、Python HDF5 API、本机 PostgreSQL TCP 和 Influx HTTP 访问，计时结果只作为各配置内部观察。")
    para(doc, "三文件归档测试在 32 次预热后执行 512 次单通道 1 秒读取，报告 P50/P95。共享清单含 1、10、60 秒和全记录的单通道与全部通道查询；下文只列可核对的同类 1 秒单通道结果。Influx 默认热缓冲测试每组仅取 4 条开发查询，Parquet 快照测试每组仅取 2 条，均不纳入系统间延迟排名。")

    doc.add_page_break()
    heading(doc, "5 预实验结果")
    add_table(doc, "表 1  三份记录的文件层物理字节数", ["记录", "原 EDF B", "Zstd 3 B", "EDB 60秒 B", "EDB 原文件比"], size_data, [2.0, 3.0, 3.0, 3.1, 3.0])
    para(doc, "表 1 的 EDB 与 Zstd 均是实际物理文件字节数。EDB 只保存实验导入的数字信号及其文件结构，整文件 Zstd 压缩完整 EDF，二者包含内容并非完全相同；该表呈现归档形态差异，不能单独归因于编码算法。三份记录均通过 EDB 全量回读。")
    archive_data = []
    for r in pilot_archive:
        label = labels[Path(r["file"]).stem]
        archive_data.append([label, f'{int(r["edb_B"]):,}', f'{100*int(r["edb_B"])/int(r["raw_B"]):.2f}%',
                             f'{float(r["query_p50_us"]):.1f}', f'{float(r["query_p95_us"]):.1f}'])
    add_table(doc, "表 2  自动窗口 EDB 归档读取结果", ["记录", "EDB B", "原始样本比", "P50 微秒", "P95 微秒"], archive_data, [2.0, 3.1, 3.2, 2.9, 2.9])
    para(doc, "表 2 使用 30 秒物理窗口，比例分母是原始数字样本字节，与表 1 的原 EDF 文件分母不同。计时仅覆盖预热后的 EDB Reader 读取；EDF 解析和读取结果的哈希验证不在查询计时内。")

    query_data = []
    system_names = {("hdf5", "gzip4-shuffle-10s"): "HDF5 10秒", ("hdf5", "gzip4-shuffle-60s"): "HDF5 60秒",
                    ("edb", "smallest-60s"): "EDB 60秒", ("timescale", "row"): "Timescale 行",
                    ("timescale", "compressed"): "Timescale 压缩"}
    for r in shared:
        if r["group"] != "single" or r["window_seconds"] != "1":
            continue
        name = system_names.get((r["system"], r["config"]))
        if not name:
            continue
        size = r.get("file_B") or r.get("storage_dir_B") or ""
        query_data.append([name, f'{int(size):,}' if size else "—", r["queries"],
                           f'{float(r["p50_us"]):.1f}', f'{float(r["p95_us"]):.1f}'])
    add_table(doc, "表 3  闭眼记录的共享清单单通道 1 秒查询", ["配置", "占用 B", "查询数", "P50 微秒", "P95 微秒"], query_data, [3.3, 3.3, 2.1, 2.9, 2.9])
    para(doc, "表 3 中 HDF5/EDB 为文件字节，Timescale 为各模式 hypertable 字节，物理边界仍不完全相同。Timescale 行模式约 103 MB，压缩模式约 2.65 MB，说明当前关系表结构存在显著行存储开销，但该结果不代表总数据库占用。Influx 默认短时运行没有 Parquet 文件，目录占 22,522,311 B；它仅测了每组 4 条开发查询，故未列入表 3。另一次加快快照的独立运行写入 1,080,000 点，停止后 Parquet 文件共 9,676,959 B、整个目录 10,411,530 B，查询前已有 4 个 Parquet 文件且抽样查询通过；该目录仍包含元数据和 WAL。")
    est_data = []
    for r in estimate:
        est_data.append([r["mode"], r["chunks"], r["estimated_comparable"], r["reused"],
                         f'{100*float(r["estimate_abs_relative_error_p50"]):.2f}%',
                         f'{100*float(r["estimate_abs_relative_error_p95"]):.2f}%'])
    add_table(doc, "表 4  闭眼记录的估算器审计", ["模式", "块数", "可比探索", "复用", "误差 P50", "误差 P95"], est_data, [2.4, 1.8, 2.5, 1.8, 3.0, 3.0])
    para(doc, "表 4 以 30 秒通道块测量。40 块最终均选择 LPC-Rice，18 块探索、22 块复用，未出现计划算法与实际算法不一致的回退。样本同质性较高，无法据此证明自适应选择优于固定 LPC-Rice；尚需在跨来源记录上增加穷举最优、固定算法与关闭复用的消融实验。")

    heading(doc, "6 讨论与效度边界")
    para(doc, "现有结果支持三个有限判断。第一，当前 EDB 实现能够对三份记录完成无损压缩、索引定位与短区间回读。第二，估算器对闭眼记录中有可比真实载荷的探索块给出了较小的相对误差，但这不是全候选选择正确率。第三，HDF5 与两种时序数据库适配器能够按同一逻辑区间返回一致的数字采样，为后续公平实验建立了可复用工作负载。")
    para(doc, "主要威胁包括记录来源单一、只测一次、同一系列的 24 位信号、powersave 供电模式、跨语言与跨进程查询路径不同，以及对象边界不同。压缩结果尚未分离编码 payload 与文件元数据、通道目录、索引的贡献；数据库导入时间也未统一为相同的持久化边界。正式投稿需要公开多来源数据、至少三次独立运行、统一的客户端接口与冷/热缓存状态，并将注释和元数据是否纳入比较写清。")

    heading(doc, "7 结论")
    para(doc, "本文提出并实现了以载荷估算辅助候选选择的脑电无损编码路径及支持区间读取的 EDB 存储布局，建立了面向 EDF 原始数字样本的文件与时序数据库对照脚本。在现有三份同系列记录上，系统完成无损回读并获得表 1—4 所示预实验结果。下一阶段应以公开且异质的数据集检验估算选择的真实收益，并在统一访问与计时边界后评估完整存储引擎的空间、写入与查询权衡。")

    heading(doc, "参考文献")
    references = [
        "[1] Kemp B, Olivan J. European data format 'plus' (EDF+), an EDF alike standard format for the exchange of physiological data. Clinical Neurophysiology, 2003, 114(9): 1755–1761. DOI: 10.1016/S1388-2457(03)00123-8.",
        "[2] The HDF Group. Chunking in HDF5. https://portal.hdfgroup.org/documentation/hdf5/latest/hdf5_chunking.html （访问日期：2026-11-25）.",
        "[3] Timescale. About compression. https://github.com/timescale/docs/blob/latest/use-timescale/compression/about-compression.md （访问日期：2026-11-25）.",
        "[4] InfluxData. InfluxDB 3 Core internals. https://docs.influxdata.com/influxdb3/core/reference/internals/durability/ （访问日期：2026-11-25）.",
        "[5] InfluxData. InfluxDB 3 Core configuration options. https://docs.influxdata.com/influxdb3/core/reference/config-options/ （访问日期：2026-11-25）.",
    ]
    for ref in references:
        para(doc, ref)

    footer = sec.footer.paragraphs[0]
    footer.alignment = WD_ALIGN_PARAGRAPH.CENTER
    footer.add_run("脑电自适应压缩编码与存储预实验  ·  2026年11月")
    OUTPUT.parent.mkdir(parents=True, exist_ok=True)
    doc.save(OUTPUT)
    print(OUTPUT)


if __name__ == "__main__":
    main()
