# -*- coding: utf-8 -*-
"""负向探针：把「结论清单」改坏 ⇒ Hermes 闸门 35 必须精确报红。

⚠️ 在**隔离副本**里跑（共享工作树不受影响）：
   PROBE_MODE=ui      bash scripts/probe-run.sh hermes-gates.sh scripts/probe_conclusions_gates.py
   PROBE_MODE=phantom bash scripts/probe-run.sh hermes-gates.sh scripts/probe_conclusions_gates.py
   PROBE_MODE=form    bash scripts/probe-run.sh hermes-gates.sh scripts/probe_conclusions_gates.py

三种形态各咬一次（判据不依赖写法 ⇒ 三种写法都必须报红）：
  ui      —— 把 weather_risk 的「界面」改回「车况页」（复现 v0.215.0 修掉的那个谎）
  phantom —— 往清单里**加一条新**的假条目，字段名用 camelCase 形态
  form    —— 把 sentry_state 的「服务端」换成一个 App 读不到的字段名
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

elif MODE == 'form':
    hit = find('sentry_state')
    if hit is None:
        print('probe: 清单里没有 sentry_state，探针 form 失效')
        raise SystemExit(1)
    hit['服务端'] = '/status sentry_mode_raw'
    print('probe form: sentry_state 的服务端已换成 App 读不到的字段名')

else:
    print('未知 PROBE_MODE: %s' % MODE)
    raise SystemExit(2)

MAN.write_text(json.dumps(data, ensure_ascii=False, indent=2) + '\n',
                encoding='utf-8', newline='')
