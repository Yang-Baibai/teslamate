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
      ⚠️ **v0.221.0 已订正**：② 现在**由闸门 36 机检**了 —— 对应关系写进清单的
      `_页面源文件`，由 scripts/check_conclusions_page_refs.py 核对
      （「服务端」栏只有端点名的条目仍机检不了 ⇒ 闸门 36 会显式列出来）。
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
MAIN = pathlib.Path('api/main.go')
API_KT = pathlib.Path('app-android/app/src/main/java/com/teslamate/app/Api.kt')


def norm(s):
    return re.sub(r'[^a-z0-9]', '', s.lower())


def server_endpoints():
    """服务端**真的有的**端点名（从 api/main.go 的路由表读，不靠猜）。"""
    out = set()
    if not MAIN.exists():
        return out
    txt = MAIN.read_text(encoding='utf-8', errors='replace')
    for m in re.finditer(r'mux\.HandleFunc\("[A-Z]+\s+([^"]+)"', txt):
        # ⚠️ 路径里的参数名**不止一种**：`{id}` 与 `{car_id}` 都有人写
        #   （main.go 里 /driving_profile / /energy_profile / /climb_model / /stay_points
        #    用的是 {car_id}）⇒ 只认 {id} 会漏掉四个真端点（v0.216.0 实测踩到）。
        mm = re.search(r'/cars/\{[^}]+\}/([A-Za-z0-9_]+)', m.group(1))
        if mm:
            out.add(mm.group(1))
    return out


def app_called_endpoints():
    """App **真的调过**的端点名（从 Api.kt 里引号里的请求路径读）。"""
    out = set()
    if not API_KT.exists():
        return out
    txt = API_KT.read_text(encoding='utf-8', errors='replace')
    for m in re.finditer(r'"(/api/v1/cars/[^"?]+)', txt):
        mm = re.search(r'/cars/[^/]+/([A-Za-z0-9_]+)', m.group(1))
        if mm:
            out.add(mm.group(1))
    return out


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

    # ⚠️ **端点一致性**（v0.216.0）：清单「服务端」栏的**第一个端点**，
    #   服务端**真的要有**（从 api/main.go 的路由表读），
    #   而且 App **真的调过**它（从 Api.kt 里引号里的请求路径读）。
    # ⇒ 这一条能抓住「端点名写对了但 App 根本不调」的假声明
    #   （v0.216.0 实测：fault_codes 写 `/alerts`，而 App 读的是 `/status` 的 telemetry 块）。
    # ⚠️ **管不到的边界（v0.216.0 实测）**：只能验「App 调过这个端点」，
    #   **验不了**「这条结论真的从它取」—— 把首端点改成 App 调过的**另一个**端点
    #   （例：odometer 改成 /battery）⇒ 闸门**不会**红 ⇒ 只能靠人读。
    routes = server_endpoints()
    called = app_called_endpoints()
    if not routes or not called:
        print('端点表读不出来（服务端路由 %d 个 / App 调用 %d 个）—— 判据本身坏了'
              % (len(routes), len(called)))
        return 1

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
        # 端点一致性：**按位置**取「服务端」栏**开头**的那个端点（清单的书写约定）。
        # ⚠️ v0.216.0 第一版写成了 `sorted(...)[0]` ⇒ 那是**字母序**不是位置序
        #   ⇒ 多数条目落到字段名上（如 odometer_km）⇒ 判据**静默跳过**（假绿）。
        m_ep = re.match(r'\s*/([A-Za-z0-9_]+)', str(src))
        if not m_ep:
            problems.append('%s 的「服务端」栏没有以 /端点 开头（%r）⇒ 写法不合规' % (cid, src))
        else:
            ep = m_ep.group(1)
            if ep not in routes:
                problems.append('%s 的「服务端」栏开头写的端点 /%s 在服务端**不存在**'
                                '（api/main.go 的路由表里没有它）' % (cid, ep))
            elif ep not in called:
                problems.append('%s 的服务端端点 /%s 服务端有、但 App **根本没调过**它'
                                '（App 调过的端点里没有它 ⇒ 清单写错了取数路径）' % (cid, ep))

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
