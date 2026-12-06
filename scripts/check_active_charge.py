# -*- coding: utf-8 -*-
"""「正在充电」必须**不是残留会话**（v0.208.0 那条判据的落地）。

⚠️ **v0.218.0 订正**：原来的判据是「active_charge 必须等于 /charges 的第一条」
   ⇒ 而 /charges **只列已闭合的会话**（实测：进行中的那一场不在列表里）
   ⇒ 车**正在充电**时判据**必然红**（实测 2026-12-06 12:35：active=107（进行中），
   而 /charges 第一条 = 106（11-30 那场，已闭合））
   ⇒ 而「真红」（残留会话冒充在充）也是同一个红 ⇒ 分不开。

⇒ 现在的判据（v0.208.0 的本意）：**残留 = 一早就该闭合、却还开着的旧会话**。
   active_charge 若存在，它必须是**最新那一场**（后来的都闭合了，它还没闭合）
   ⇒ 判据：**它的开始时刻必须晚于最近一场已闭合会话的结束时刻**。

⚠️ 为什么单独抽成一个文件：判据要**能被负向探针直接咬**（AGENTS.md 的规矩）
   ⇒ 内联在 smoke.sh 里的话，探针只能复制一份逻辑来测（测的不是真家伙）。

用法：SA_ST / SA_CH 两个环境变量（/status 与 /charges?limit=1 的原始 JSON）
      ⇒ 退出码 0 = 过；非 0 = 不自洽（并打印原因）。
"""
from __future__ import annotations

import datetime
import json
import os
import sys


def parse_ts(value):
    """ISO 时间 → datetime（解析不了就返回 None ⇒ 判据没法跑）。"""
    if not value:
        return None
    try:
        return datetime.datetime.fromisoformat(str(value).replace("Z", "+00:00"))
    except Exception:
        return None


def check(status_json, charges_json):
    """返回 (是否通过, 原因)。"""
    items = charges_json if isinstance(charges_json, list) else (charges_json.get("charges") or [])
    if not items:
        return False, "charges 列表为空 ⇒ 判据没法跑"
    ac = status_json.get("active_charge")
    if not ac:
        return True, "没有进行中的会话 ⇒ 通过"
    last_end = parse_ts(items[0].get("end_date"))
    ac_start = parse_ts(ac.get("started_at"))
    if last_end is None or ac_start is None:
        return False, ("时间字段缺失 ⇒ 判据没法跑（active=%r / 最近一场 end=%r）"
                       % (ac.get("charge_id"), items[0].get("end_date")))
    if ac_start < last_end:
        return False, ("active_charge 的会话 %s 开始于 %s，早于最近一场已闭合会话的结束时刻 %s"
                       " ⇒ 它是被漏闭合的残留会话"
                       % (ac.get("charge_id"), ac.get("started_at"), items[0].get("end_date")))
    return True, ("active_charge 的会话 %s 是最新那一场（开始于 %s，晚于最近一场已闭合的 %s）"
                  % (ac.get("charge_id"), ac.get("started_at"), items[0].get("end_date")))


def main() -> int:
    try:
        st = json.loads(os.environ.get("SA_ST") or "null")
        ch = json.loads(os.environ.get("SA_CH") or "null")
    except Exception as e:
        print("状态/会话 JSON 解析失败：%r" % (e,))
        return 1
    ok, why = check(st if isinstance(st, dict) else {},
                    ch if isinstance(ch, (list, dict)) else [])
    print(why)
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
