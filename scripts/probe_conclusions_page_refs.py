# -*- coding: utf-8 -*-
"""闸门 36（清单「界面」栏 ↔ App 页面源文件对账）的**负向探针**。

用法（在共享工作树里跑 ⇒ 改坏的是**隔离副本**，共享工作树不动）：
    PROBE_CASE=comment bash scripts/probe-run.sh hermes-gates.sh scripts/probe_conclusions_page_refs.py
    PROBE_CASE=1      bash scripts/probe-run.sh hermes-gates.sh scripts/probe_conclusions_page_refs.py

**用例可以用序号，也可以用名字**（两个都认 ⇒ 文档里怎么写都能复跑）：
    1 comment       只在**注释**里提到那个标识符 + 把「界面」改成那一页 ⇒ 必须红
                    （验「先剥注释」这条是真判据：不剥就会假绿）
    2 wrongpage     「界面」改成没渲染它的那一页 ⇒ 必须红
    3 nomap         删掉 _页面源文件 ⇒ 必须红（闸门不许是空壳）
    4 nofile        地图里登记一个不存在的文件 ⇒ 必须红
    5 model         地图里登记模型层 Api.kt ⇒ 必须红
    6 primitive     地图里登记通用 UI 原语（ui/Widgets.kt）⇒ 必须红（放水）
    7 unknownpage   「界面」写一个没登记的页面名 ⇒ 必须红
    8 allexempt     把所有条目都声明成「未在 App 展示」⇒ 必须红（checked==0 ⇒ 空壳）
    9 phantomfield  「服务端」栏写成只在模型层声明、界面层从不读的字段 ⇒ 必须红

每个用例都必须让**闸门 36 报红**（输出里出现「✗ 清单的「界面」栏与 App 实际渲染对不上」）
—— 闸门跑绿不等于它在检查东西。
"""
import json
import os
import pathlib
import sys

ROOT = pathlib.Path.cwd()
MAN = ROOT / 'docs/app-conclusions.json'
UI_DIR = ROOT / 'app-android/app/src/main/java/com/teslamate/app/ui'

NUM2NAME = {
    '1': 'comment', '2': 'wrongpage', '3': 'nomap', '4': 'nofile',
    '5': 'model', '6': 'primitive', '7': 'unknownpage',
    '8': 'allexempt', '9': 'phantomfield',
}
NAME2NUM = dict((v, k) for k, v in NUM2NAME.items())


def resolve(case):
    c = str(case).strip()
    if c in NUM2NAME:
        return c
    if c in NAME2NUM:
        return NAME2NUM[c]
    raise SystemExit('未知用例 %r（可用：1~9 或 %s）' % (c, '、'.join(NUM2NAME.values())))


def load():
    return json.loads(MAN.read_text(encoding='utf-8'))


def save(d):
    MAN.write_text(json.dumps(d, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')


def item(d, cid):
    for it in d['结论清单']:
        if it.get('id') == cid:
            return it
    raise SystemExit('找不到条目 %s' % cid)


def main():
    case = resolve(os.environ.get('PROBE_CASE', '1'))
    d = load()
    if case == '1':
        it = item(d, 'charge_outcome')
        it['界面'] = '充电详情'
        save(d)
        p = UI_DIR / 'ChargeComponents.kt'
        t = p.read_text(encoding='utf-8')
        p.write_text(t + '\n// charge_outcome 这条结论其实不在这一页\n', encoding='utf-8')
    elif case == '2':
        it = item(d, 'range_floor')
        it['界面'] = '用量页'
        save(d)
    elif case == '3':
        del d['_页面源文件']
        save(d)
    elif case == '4':
        d['_页面源文件']['用量页'].append('ui/NoSuchFileAtAll.kt')
        save(d)
    elif case == '5':
        d['_页面源文件']['用量页'].append('Api.kt')
        save(d)
    elif case == '6':
        d['_页面源文件']['用量页'].append('ui/Widgets.kt')
        save(d)
    elif case == '7':
        it = item(d, 'range_floor')
        it['界面'] = '行程页'
        save(d)
    elif case == '8':
        for it in d['结论清单']:
            it['界面'] = '未在 App 展示'
        save(d)
    elif case == '9':
        it = item(d, 'fault_codes')
        it['服务端'] = '/status active_alerts'
        save(d)
    else:
        raise SystemExit('未知用例 %s' % case)
    print('（探针已改坏副本：用例 %s = %s）' % (case, NUM2NAME[case]))
    return 0


if __name__ == '__main__':
    sys.exit(main())
