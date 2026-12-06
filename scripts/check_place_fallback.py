# -*- coding: utf-8 -*-
"""地名兜底必须与缓存**逐字一致**（v0.219.0）。

## 判据（**双向**）

· **DB 侧**（外层用 psql 取）：「TeslaMate 没给出地址」的那些行 ＋
  它们坐标对应的缓存地名（缓存里没有 ⇒ 空串）；
· **API 侧**：同样这些行的地名，**必须**与 DB 侧**逐字相同**。

  · API 空、DB 有 ⇒ **红**：缓存里的地名**读不出来**
    ⇒ 说明「写入时的坐标键」与「JOIN 时的坐标键」没对上 ⇒ 兜底**静默失效**；
  · API 有、DB 空 ⇒ **红**：凭空冒出来的名字；
  · 两边都有但不一样 ⇒ **红**：取值写错了。

## 为什么需要这条

兜底地名的链路是「后台按坐标算出键 → 落库 → 接口按坐标算键去 JOIN」。
两处各写一遍坐标表达式 ⇒ **一旦不一致（少一位小数、单位搞错、改了其中一个）**，
兜底会**静默失效**：接口返回空地名，而缓存里明明有地名。

⚠️ 编译、单测、静态闸门**全都发现不了**这种错 ⇒ 只有**对着数据比**才发现得了。

## 为什么单独抽成一个文件

判据要**能被负向探针直接咬**（AGENTS.md 的规矩）
⇒ 内联在 smoke.sh 里的话，探针只能复制一份逻辑来测（测的不是真家伙）。

## 用法

环境变量：
  SA_DRIVES  —— /api/v1/cars/1/drives?limit=20 的原始 JSON
  SA_CHARGES —— /api/v1/cars/1/charges?limit=20 的原始 JSON
  SA_PLACE_DB —— psql 的 TSV：「D<行程id>|<地名>」/「C<充电id>|<地名>」（每行一条）

退出码 0 = 通过；非 0 = 不一致（并打印原因）。
"""
from __future__ import annotations

import json
import os
import sys


def parse_db(text):
    """psql 的 TSV → {(种类, id): 地名}；顺带认出版本里的错误行。

    行格式：「D<行程id>|<地名>」/「C<充电id>|<地名>」。
    ⚠️ **格式错乱要能看出来** ⇒ 返回 (映射, 错误列表)。
    """
    rows = {}
    errors = []
    for raw in (text or "").splitlines():
        line = raw.strip()
        if not line:
            continue
        if "ERROR" in line or "psql:" in line or "could not connect" in line:
            errors.append(line)
            continue
        if len(line) < 2 or line[0] not in ("D", "C"):
            errors.append(line)
            continue
        before, sep, rest = line.partition("|")
        rid = before[1:].strip()
        if not sep or not rid.isdigit():
            errors.append(line)
            continue
        rows[(line[0], rid)] = rest
    return rows, errors


def _items(payload):
    if isinstance(payload, list):
        return payload
    if isinstance(payload, dict):
        for key in ("items", "drives", "charges"):
            v = payload.get(key)
            if isinstance(v, list):
                return v
    return []


def check(drives, charges, db_rows, db_errors):
    """返回 (是否通过, 原因)。**纯函数** ⇒ 单测/探针能直接咬。"""
    if db_errors:
        return False, "DB 侧取数失败（%d 行异常）：%s" % (len(db_errors), db_errors[0][:120])
    if not db_rows:
        # ⚠️ 没有「缺地址」的行可查 ⇒ **判据没法跑**（不是「通过」）。
        #   这与 v0.159.0 那条订正同型：「数据还没到」是合法状态，不是判据错了。
        return True, "没有「TeslaMate 没给出地址」的行可查 ⇒ 判据没法跑（本轮无事可查）"

    api = {}
    for row in _items(drives):
        rid = str(row.get("id"))
        api[("D", rid)] = row.get("start_place") or ""
    for row in _items(charges):
        rid = str(row.get("id"))
        api[("C", rid)] = row.get("place") or ""

    bad = []
    checked = 0
    for (kind, rid), want in sorted(db_rows.items()):
        if (kind, rid) not in api:
            continue  # 不在这次接口返回的页里 ⇒ 跳过（不是不一致）
        checked += 1
        got = api[(kind, rid)]
        if got != want:
            bad.append("%s%s：接口显示 %r，缓存里是 %r" % (kind, rid, got, want))
    if not checked:
        return True, "接口这次没返回可比的行（%d 行在库里但不在返回页里）⇒ 判据没法跑" % len(db_rows)
    if bad:
        return False, "地名兜底与缓存不一致（%d/%d 行）：%s" % (len(bad), checked, bad[0])
    return True, "地名兜底与缓存逐字一致（比了 %d 行）" % checked


def main() -> int:
    try:
        drives = json.loads(os.environ.get("SA_DRIVES") or "null")
        charges = json.loads(os.environ.get("SA_CHARGES") or "null")
    except Exception as e:
        print("接口 JSON 解析失败：%r" % (e,))
        return 1
    rows, errors = parse_db(os.environ.get("SA_PLACE_DB") or "")
    ok, why = check(drives, charges, rows, errors)
    print(why)
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
