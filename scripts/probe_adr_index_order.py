# -*- coding: utf-8 -*-
"""负向探针：把 ADR 索引表的**最后两行对调** ⇒ 服务端闸门 ⑧（索引表行序）必须报红。

⚠️ 在**隔离副本**里跑（scripts/probe-run.sh）⇒ 共享工作树不受影响。

⚠️ 为什么要有这道探针：闸门跑绿**不等于**它在检查东西 ——
   判据只认一种写法形态时，另一种写法会**静默放行**。
"""
import pathlib
import re

ADR = pathlib.Path('docs/adr.md')
if not ADR.exists():
    print('probe: 找不到 docs/adr.md，探针失效')
    raise SystemExit(1)

src = ADR.read_text(encoding='utf-8', errors='replace')
# ⚠️ 按**行**处理（不写死行尾）—— CRLF / LF 都能用。
lines = src.split('\n')

idx = [i for i, ln in enumerate(lines) if re.match(r'^\|\s*\d+\s*\|', ln)]
if len(idx) < 2:
    print('probe: 找不到索引表行，探针失效')
    raise SystemExit(1)

i, j = idx[-2], idx[-1]
a = re.match(r'^\|\s*(\d+)', lines[i]).group(1)
b = re.match(r'^\|\s*(\d+)', lines[j]).group(1)
lines[i], lines[j] = lines[j], lines[i]
ADR.write_text('\n'.join(lines), encoding='utf-8', newline='')
print('probe: ADR 索引表最后两行已对调（#%s 与 #%s）' % (a, b))