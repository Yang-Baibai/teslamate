# -*- coding: utf-8 -*-
"""负向探针：把「结论清单」改坏 ⇒ Hermes 闸门 34 / 35 必须精确报红。

⚠️ 在**隔离副本**里跑（共享工作树不受影响）：
   PROBE_MODE=<模式> bash scripts/probe-run.sh hermes-gates.sh scripts/probe_conclusions_gates.py

**九种形态各咬一次**（v0.216.0；判据不依赖写法 ⇒ 每种写法都必须报红）：

  闸门 35（清单 ↔ App 源码的引用对账）：
  ui       —— 把 weather_risk 的「界面」改回「车况页」（复现 v0.215.0 修掉的那个谎）
               ⇒ 连带触发闸门 34 的两栏自相矛盾（client_source 说「App 未读」）
  phantom  —— 往清单里**加一条新**的假条目，字段名用 camelCase 形态
  form     —— 把 sentry_state 的「服务端」换成一个 App 读不到的字段名
  endpoint —— 把 fault_codes 的首端点改回 /alerts（服务端有、但 App 根本不调它）
  nosuchep —— 把 odometer 的首端点改成服务端**不存在**的 /nosuchendpoint

  闸门 34（client_source 的形态与出处）：
  blank     —— 清空一条 client_source（v0.216.0 起不许留空）
  local     —— 把 client_source 改成「客户端本地…」但状态仍是 covered（v0.180.0 那条）
  nofallback —— 写了本地兜底却没给出处（没有 .kt 文件）
  badfile   —— 兜底出处指向一个不存在的文件

⚠️ **v0.216.0 实测出来的边界（闸门管不到，只能靠人读）**：
   把某条的**首端点**改成「App 确实调过、但不是为这条结论」的另一个端点
   （例：odometer 的首端点改成 /battery）⇒ 闸门**不会**红
   ⇒ 端点判据只验「App 调过这个端点」，**验不了**「这条结论真的从它取」。
   ⇒ 正因为抓不住，这一形态**故意没有探针** —— 别把它当成漏网。
"""
import json
import os
import pathlib

MAN = pathlib.Path('docs') / 'app-conclusions.json'
MODE = os.environ.get('PROBE_MODE', 'ui')

data = json.loads(MAN.read_text(encoding='utf-8'))
items = data['结论清单']


def find(cid):
    for it in items:
        if it.get('id') == cid:
            return it
    return None


if MODE == 'ui':
    hit = find('weather_risk')
    if hit is None:
        print('probe: 清单里没有 weather_risk，探针 ui 失效')
        raise SystemExit(1)
    hit['界面'] = '车况页'
    print('probe ui: weather_risk 的界面已改回「车况页」（App 里其实没有）')

elif MODE == 'phantom':
    items.append({
        'id': 'phantom_risk_probe',
        '结论': '探针造的假结论',
        '界面': '车况页',
        '服务端': '/status phantomRiskLevel',
        'mcp': ['teslamate_status'],
        '状态': 'covered',
        'client_source': '服务端 /status phantomRiskLevel',
    })
    print('probe phantom: 已加一条 App 里不存在的假条目（字段名用 camelCase 形态）')

elif MODE == 'endpoint':
    hit = find('fault_codes')
    if hit is None:
        print('probe: 清单里没有 fault_codes，探针 endpoint 失效')
        raise SystemExit(1)
    hit['服务端'] = '/alerts'
    print('probe endpoint: fault_codes 的服务端端点已改回 /alerts（App 根本不调它）')

elif MODE == 'nosuchep':
    hit = find('odometer')
    if hit is None:
        print('probe: 清单里没有 odometer，探针 nosuchep 失效')
        raise SystemExit(1)
    # ⚠️ 首端点服务端**压根没有**，后面的字段 token 还在
    #   ⇒ 专治「只看后面 token 就放行」的写法
    hit['服务端'] = '/nosuchendpoint odometer_km / odometer_note'
    print('probe nosuchep: odometer 的首端点已改成服务端不存在的 /nosuchendpoint')

elif MODE == 'form':
    hit = find('sentry_state')
    if hit is None:
        print('probe: 清单里没有 sentry_state，探针 form 失效')
        raise SystemExit(1)
    hit['服务端'] = '/status sentry_mode_raw'
    print('probe form: sentry_state 的服务端已换成 App 读不到的字段名')

elif MODE == 'blank':
    hit = find('odometer')
    if hit is None:
        print('probe: 清单里没有 odometer，探针 blank 失效')
        raise SystemExit(1)
    hit['client_source'] = ''
    print('probe blank: odometer 的 client_source 已清空（v0.216.0 起不许留空）')

elif MODE == 'local':
    hit = find('battery_level')
    if hit is None:
        print('probe: 清单里没有 battery_level，探针 local 失效')
        raise SystemExit(1)
    # ⚠️ v0.180.0 那条：App 总是自己算 ⇒ 不许标 covered
    hit['client_source'] = '客户端本地（ui/ConsumptionModel.kt）'
    print('probe local: battery_level 的 client_source 已改成「客户端本地」（但状态仍是 covered）')

elif MODE == 'nofallback':
    hit = find('range_estimate')
    if hit is None:
        print('probe: 清单里没有 range_estimate，探针 nofallback 失效')
        raise SystemExit(1)
    hit['client_source'] = '服务端 /range_estimate（取不到时用本地模型兜底）'
    print('probe nofallback: range_estimate 写了兜底却没给出处（没有 .kt 文件）')

elif MODE == 'badfile':
    hit = find('maintenance')
    if hit is None:
        print('probe: 清单里没有 maintenance，探针 badfile 失效')
        raise SystemExit(1)
    hit['client_source'] = '服务端 /maintenance（取不到时用本地基准兜底：ui/NotThere.kt 的 maintenanceReminders）'
    print('probe badfile: maintenance 的兜底出处指向一个不存在的文件')

else:
    print('未知 PROBE_MODE: %s' % MODE)
    raise SystemExit(2)

MAN.write_text(json.dumps(data, ensure_ascii=False, indent=2) + '\n',
                encoding='utf-8', newline='')
