"""Generate deterministic, original TXT fixtures for Doge Reader tests."""

from pathlib import Path


ROOT = Path(__file__).resolve().parent / "reader-samples"


def write(name: str, text: str, encoding: str = "utf-8") -> None:
    path = ROOT / name
    path.parent.mkdir(parents=True, exist_ok=True)
    data = text.encode(encoding)
    path.write_bytes(data)
    print(f"{name}: {len(data)} bytes, encoding={encoding}")


def main() -> None:
    chinese = """前言

P5 阅读器测试文本，用于检查中文宋体或黑体的字形、标点、换行与段落间距。

第一章 集合与函数

设集合 A 等于一、二、三，集合 B 等于二、三、四，那么两个集合的交集是二和三。函数描述两个变量之间的对应关系，定义域、值域和对应法则是函数的三要素。学习时先画数轴，再观察区间的端点是否包含。

第二章 三角函数

在直角三角形中，锐角的正弦是对边与斜边之比，余弦是邻边与斜边之比，正切是对边与邻边之比。单位圆可以帮助我们理解任意角的三角函数，以及角度制与弧度制的换算。

第三章 阅读与记忆

每天安排一段安静的阅读时间，把新知识讲给别人听，并在一周后重新复习。阅读进度保存、书签和字体大小调整，都是长时间学习时很实用的功能。
"""
    english = """Chapter 1 The Power of Practice

Learning a language is like building a bridge between two worlds. A steady habit matters more than a single long study session. Read a short passage aloud, note one useful phrase, and try to use it in a sentence of your own.

Small steps accumulate over time. When you meet an unfamiliar word, first guess its meaning from the surrounding context, then check a dictionary and write down a fresh example. This active process makes the word easier to remember.

Chapter 2 A Reading Routine

Choose a quiet place and a regular time for reading. Before you begin, look at the title and predict the main idea. While reading, mark the sentences that carry the key message. After reading, summarize the passage in three sentences without looking at the text.

Chapter 3 Looking Ahead

Progress is not always a straight line. Some days will feel easy and others will feel slow. Keep the material at a level that is interesting but still understandable, and return to earlier passages whenever you need a reminder.
"""
    mixed = """第一单元 Mixed Language Notes

数学符号：π ≈ 3.14159，√2 ≈ 1.414，α + β = 90°，x² + y² = r²。科学词汇：photosynthesis 光合作用，gravity 重力，algorithm 算法。

第二单元 中英混排

今天的阅读计划是 Read for twenty minutes，然后整理三条笔记：first, key idea；second, useful expression；third, a question to explore。请检查中文、English、数字 12345 与标点是否正确显示。

Special symbols: ∞ ≠ ≤ ≥ ± × ÷ ∑ ∫ → ← ↑ ↓ ✓ ℃ ℉ μ Ω。

Emoji check: 📚 ✏️ 🌱 🚀

第三单元 结尾

这一节的最后一段用于测试滚动或翻页后的续读，以及退出后再次打开时是否回到原来的位置。"""
    gbk = """前言

这是一份使用 GBK 编码保存的中文测试文件。如果阅读器只按 UTF-8 解码，这一段会出现乱码或无法显示。

第一章 编码测试

春江潮水连海平，海上明月共潮生。语言文字是知识的载体，正确识别字符编码，才能保留原文的意思。

第二章 结束语

本段包含常用中文标点：逗号，句号。问号？感叹号！以及数字 2026 和英文单词 reader。
"""
    bom = """\ufeff第一章 UTF-8 BOM 测试

这份文件以 UTF-8 字节顺序标记开头，用来观察阅读器是否会显示不可见的 BOM 字符，以及章节第一行是否仍然完整。

第二章 对照

普通中文应清晰显示，英文与数字 123 ABC 应保持原有顺序。"""
    write("P5_Chinese_UTF8.txt", chinese)
    write("P5_English.txt", english)
    write("P5_Mixed_UTF8.txt", mixed)
    write("P5_UTF8_BOM.txt", bom)
    write("P5_GBK.txt", gbk, "gbk")

# Long notes: eight chapters, 120 paragraphs each (~400 KB UTF-8), original synthetic prose.
    topics = [
        ("函数与方程", "先确定定义域，再化简解析式，最后结合图像检查零点所在的区间。"),
        ("平面向量", "用有向线段表示向量，注意模长、方向以及数量积的几何意义。"),
        ("三角恒等变换", "从同角三角函数关系出发，逐步推导和角公式与二倍角公式。"),
        ("数列", "观察相邻项之差或之比，验证通项公式后，再用数学归纳法说明结论。"),
        ("立体几何", "先找线面位置关系，再把空间角转化为平面角，最后回到原图核对。"),
        ("解析几何", "设点、列式、消元，关注判别式与参数的取值范围，避免增解或漏解。"),
        ("概率统计", "明确样本空间，区分互斥事件与独立事件，并结合频率理解概率。"),
        ("英语阅读", "先读题干抓关键词，再回到原文定位同义替换，最后用完整句子作答。"),
    ]
    parts = ["前言\n\n这是一份为阅读器压力测试生成的长篇学习资料，所有内容均为本次测试原创。\n"]
    for c, (title, tip) in enumerate(topics, 1):
        parts.append(f"\n第{c}章 {title}\n\n")
        for p in range(1, 121):
            sentence = (
                f"第{c}章第{p}段：{tip}"
                f"复习时把例题的条件、目标与关键步骤写在同一页上，隔一天再独立完成一遍。"
                f"如果结果与估算不一致，就回到定义检查每一步的依据，并记录容易忽略的边界条件。"
                f"Reading tip {p}: explain the idea in your own words and connect it with a worked example."
            )
            parts.append(sentence + "\n\n")
    write("P5_Long_Study.txt", "".join(parts))

    nested = """第一章 子目录测试

这份文件位于 Favorite 下的子目录中，用于验证文件夹进入、返回和嵌套路径读取。
"""
    write("P5Books/Nested_Notes.txt", nested)


if __name__ == "__main__":
    main()
