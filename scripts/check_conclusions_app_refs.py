# -*- coding: utf-8 -*-
"""结论清单 ↔ App 源码 的引用对账（Hermes 闸门 35 调用；也可以单独跑）。

⚠️ **为什么要有它（v0.215.0 实测）**：闸门 33 / 34 查的是「清单里的条目对不对」，
   **查不出清单本身说谎**。实测 `weather_risk` 写着「界面：车况页 / 服务端：/status weather_risk」
   而 App 源码里一个 weather 字样都没有（只有飞书推送与 MCP 读它）⇒ 那条「界面」是假的，
   而闸门 33 / 34 全绿。

⇒ 判据（**按事实判，与写法无关**）：
   清单里凡是**声称在 App 界面展示**的条目，「服务端」栏写出的**每一个标识符**
   （端点名或字段名）都必须在 App 源码里真的被引用。
   · 归一化后比对（去掉 `_` `-` `/` 等非字母数字、转小写）⇒ snake_case / camelCase /
     PascalCase / 「/status a / b」这种分栏写法**全都等价**，判据不依赖任何一种写法形态；
   · **全称量化**（每一个都要命中）而不是「至少一个」—— 否则通用词会把假声明放过去
     （v0.215.0 实测：weather_risk 唯一命中的就是 `status`，而它出现在 13 条里（2026-12-05 实测））；
   · 「服务端」为 null = 客户端本地算 ⇒ 不归这道闸门管（闸门 34 管）；
   · **不在 App 展示**的条目必须在「界面」栏明写（含「未在 App 展示」/「未展示」/
     「不在 App」/「App 未」），否则一律按「声称在 App 展示」处理。

⚠️ 这道判据**管不到**的（写清楚，别当它万能）：
   ① 「服务端」栏写了**真实存在但用错**的字段（v0.215.0 实测：sentry_state 条目写成
      `/status fleet_state`）—— 字段真实、App 也读得到 ⇒ 只能靠人读；
   ② 「界面」栏写了**没渲染它**的页面 —— 页面与源文件的对应关系不是机械判据
      （组件文件与常驻文案都在 ui/ 下）⇒ 也只能靠人读。
"""
import json
import pathlib
import re
import sys

MAN = pathlib.Path('docs/app-conclusions.json')
APP = pathlib.Path('app-android/app/src/main')
TOK = re.compile(r'[A-Za-z][A-Za-z0-9_]{3,}')
NOT_ON_APP = ('未在 App', '未展示', '不在 App', 'App 未')
MIN_APP_CHARS = 100000


def norm(s):
    return re.sub(r'[^a-z0-9]', '', s.lower())


def main():
    if not MAN.exists():
        print('找不到 docs/app-conclusions.json')
        return 1
    try:
        data = json.loads(MAN.read_text(encoding='utf-8'))
    except Exception as e:
        print('清单不是合法 JSON：%s' % e)
        return 1

    items = data.get('结论清单') or []
    if not items:
        print('清单是空的 —— 那等于没对账')
        return 1
    if not APP.is_dir():
        print('找不到 app-android/app/src/main —— 这道闸门要跟着改')
        return 1

    app = '\n'.join(p.read_text(encoding='utf-8', errors='replace')
                    for p in sorted(APP.rglob('*.kt')))
    if len(app) < MIN_APP_CHARS:
        print('App 源码只读到 %d 字符 —— 判据本身坏了（读错目录？）' % len(app))
        return 1
    appn = norm(app)

    problems = []
    checked = 0
    exempt = []
    for it in items:
        cid = it.get('id') or '(无 id)'
        ui = str(it.get('界面') or '')
        src = it.get('服务端')
        if any(k in ui for k in NOT_ON_APP):
            exempt.append(cid)
            continue
        if not src:
            continue  # 客户端本地算 ⇒ 闸门 34 管
        toks = sorted(set(TOK.findall(str(src))))
        if not toks:
            problems.append('%s 的「服务端」栏里一个标识符都没有（%r）⇒ 没法核对 App 读没读'
                            % (cid, src))
            continue
        checked += 1
        missing = [t for t in toks if norm(t) not in appn]
        if missing:
            problems.append('%s 声称在「%s」展示，但 App 源码里读不到：%s（服务端栏写的是 %r）'
                            % (cid, ui, '、'.join(missing), src))

    if checked == 0:
        print('清单里没有一条声称在 App 展示 ⇒ 这道闸门成了空壳（判据被绕过去了）')
        return 1

    if problems:
        print('清单里有条目在 App 上根本不存在 —— %d 处：' % len(problems))
        for pr in problems:
            print('   ', pr)
        print('   ⇒ 要么 App 真的渲染它（补代码），要么把「界面」改成实话（写明未在 App 展示）')
        print('   ⇒ 「服务端」栏只写 App 真的读了的那份（服务端多给的字段不写进来）')
        return 1

    print('清单里声称在 App 展示的 %d 条，App 源码都读得到它们的字段'
          '（另有 %d 条声明未在 App 展示：%s）'
          % (checked, len(exempt), '、'.join(exempt) if exempt else '无'))
    return 0


if __name__ == '__main__':
    sys.exit(main())
