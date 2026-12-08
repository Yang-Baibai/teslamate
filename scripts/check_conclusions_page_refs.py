# -*- coding: utf-8 -*-
"""结论清单的「界面」栏 → 页面源文件 对账（Hermes 闸门 36 调用；也可以单独跑）。

⚠️ **为什么要有它（v0.221.0 补上 v0.215.0 / v0.216.0 留的洞）**：

   闸门 35 查的是「清单里的条目在 App 里**存在**吗」
   ⇒ 它查得出「这条结论 App 根本没有」（v0.215.0 实测抓到 weather_risk），
   ⇒ 但**查不出「清单把它说在 A 页、其实它在 B 页」** ——
   因为「页面 ↔ 源文件」的对应关系不是机械判据（组件文件与常驻文案都在 ui/ 下）。

   ⇒ 现在**把对应关系写下来**（清单里的 _页面源文件）**并机检**：
   清单说这条结论在「某页」⇒ 那页登记的源文件里必须真的读得到它。

⚠️ **判据（按事实判，与写法无关）**：
   · 页面名从「界面」栏切出来（分隔符：/ ／ ＋ + 、 ，；括号里的限定词忽略，
     「记录页（路线）」⇒ 记录页）⇒ 必须在 _页面源文件 里登记 ⇒ 否则报红；
   · 登记的源文件必须**真实存在**、必须在 **ui/** 下、**不许是 Api.kt**
     （Api.kt 是模型层 ⇒ 每个字段都在那儿声明 ⇒ 放进去判据会永远绿）；
   · 标识符取「服务端」栏的**字段名**（端点那个 token 排除：端点名只出现在
     Api.kt 的请求路径里，不在页面文件里）⇒ 与闸门 35 用**同一套** TOK + norm
     （snake_case / camelCase / PascalCase 等价）；
   · **只认界面层（ui/）真正读到的那些标识符**（read_ids）：
     模型层里声明、界面却从不读的字段（比如 telemetry.active_alerts）
     不参与页面判据 —— 那是闸门 35 明写「管不到」的边界①，不归这道判据管；
   · **所有**页面合起来必须读得到**每一个** read_id（沿用闸门 35 的「全称量化」：
     否则通用词会把假声明放过去）；
   · **每一**个页面自己至少要读得到**一个** read_id（不然「A 页 / B 页」里的
     某页其实根本没渲染它）；
   · 「服务端」栏**只有端点名**（没有字段名）的条目 ⇒ **无法机检** ⇒
     **显式列出来**（不许静默跳过，也不许把闸门说成覆盖全部条目）。

⚠️ **闸门红时不许靠改「服务端」栏转绿** —— 那是编造清单事实，正是这道判据要防的。
   正确做法只有两个：① 把真正渲染它的文件登记进那一页的文件集；
   ② 或者把「界面」栏改成实话（写明它实际在哪一页 / 实际未在 App 展示）。
"""
import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
MAN = ROOT / 'docs/app-conclusions.json'
APP = ROOT / 'app-android/app/src/main/java/com/teslamate/app'
UI = APP / 'ui'

TOK = re.compile(r'[A-Za-z][A-Za-z0-9_]{3,}')
EP = re.compile(r'\s*/([A-Za-z0-9_]+)')
NOT_ON_APP = ('未在 App', '未展示', '不在 App', 'App 未')
SPLIT = re.compile(r'[/／＋+、,，]')
QUAL = re.compile(r'[（(][^）)]*[）)]')

# ⚠️ **通用 UI 原语文件**：每个页面都在用（卡片外壳 / 提示 / 文本度量 / 主题 / 动效 token）
#   ⇒ 登记进任何一页的文件集都会**放水**（只要文件里出现过那个词就算「那一页渲染它」）。
#   ⇒ 这道判据只认**内容文件**（页面本体 ＋ 它显示的卡片 ＋ 取值用的纯函数）。
PRIMITIVES = ('ui/Widgets.kt', 'ui/InfoNote.kt', 'ui/TextWidth.kt', 'ui/Theme.kt', 'ui/Motion.kt')


def norm(s):
    return re.sub(r'[^a-z0-9]', '', s.lower())


def strip_comments(t):
    """去掉注释（行注释 + 块注释/KDoc）—— 只在**代码**里找标识符。

    ⚠️ 不剥注释会被注释骗过（v0.221.0 实测，ui/ 下逐文件量出来的）：
      · `segments` 命中 `ui/Motion.kt` —— 那儿只有一句 KDoc 提到「RangeSegments.kt」；
      · `charges` 命中 `ui/StatusScreen.kt` / `ui/ChargeComponents.kt` / `ui/AppRoot.kt` —— 也都只在注释里；
      · `battery_level` 命中 `ui/RoutePlan.kt` / `ui/RouteJourney.kt` —— 同理。
    ⇒ 一条结论只要某页的文件里有句注释提到它，就算「那一页渲染它」＝假绿。
    """
    t = re.sub(r'/\*.*?\*/', ' ', t, flags=re.S)
    lines = []
    for line in t.split('\n'):
        i = line.find('//')
        lines.append(line[:i] if i >= 0 else line)
    return '\n'.join(lines)


def page_labels(ui):
    """从「界面」栏切出页面名（去掉括号限定词、去掉空白）。"""
    out = []
    for raw in SPLIT.split(str(ui)):
        name = QUAL.sub('', raw).strip()
        if name:
            out.append(name)
    return out


def ui_texts():
    """界面层（ui/ 下）每个文件的内容（归一化）。"""
    out = {}
    if not UI.is_dir():
        return out
    for p in sorted(UI.rglob('*.kt')):
        out[p.relative_to(APP).as_posix()] = norm(strip_comments(
            p.read_text(encoding='utf-8', errors='replace')))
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
    if not UI.is_dir():
        print('找不到 App 的 ui/ 目录 —— 这道闸门要跟着改')
        return 1

    items = data.get('结论清单') or []
    if not items:
        print('清单是空的 —— 那等于没对账')
        return 1

    page_files = data.get('_页面源文件') or {}
    if not page_files:
        print('清单里没有 _页面源文件（页面 ↔ 源文件的对应关系）⇒ 这道闸门成了空壳')
        return 1

    ui = ui_texts()
    if not ui:
        print('界面层（ui/）一个文件都读不到 —— 判据本身坏了')
        return 1

    problems = []
    # 登记的源文件：必须真实存在、在 ui/ 下、且不是模型层。
    page_text = {}
    for page, files in sorted(page_files.items()):
        if page.startswith('_'):
            continue  # 说明性键（_说明…），不是页面
        if not isinstance(files, list) or not files:
            problems.append('页面「%s」没有登记源文件（空列表）' % page)
            continue
        buf = []
        for f in files:
            if str(f).split('/')[-1] == 'Api.kt':
                problems.append('页面「%s」登记了模型层 Api.kt ⇒ 每个字段都在那儿声明 ⇒ 放水'
                                '（模型层不许进地图）' % page)
                continue
            if not str(f).startswith('ui/'):
                problems.append('页面「%s」登记的 %s 不在 ui/ 下 ⇒ 页面文件集只许放渲染文件'
                                % (page, f))
                continue
            if str(f) in PRIMITIVES:
                problems.append('页面「%s」登记了通用 UI 原语 %s ⇒ 每个页面都有它 ⇒ 放水'
                                '（只登记**内容文件**：页面本体 ＋ 卡片 ＋ 取值纯函数）'
                                % (page, f))
                continue
            if str(f) not in ui:
                problems.append('页面「%s」登记的源文件 %s 在 App 源码里不存在' % (page, f))
                continue
            buf.append(ui[str(f)])
        page_text[page] = ''.join(buf)

    checked = 0
    unable = []
    exempt = []
    weak = []
    for it in items:
        cid = it.get('id') or '(无 id)'
        ui_col = str(it.get('界面') or '')
        src = it.get('服务端')
        if any(k in ui_col for k in NOT_ON_APP):
            exempt.append(cid)
            continue
        if not src:
            continue  # 客户端本地算 ⇒ 闸门 34 管
        labels = page_labels(ui_col)
        if not labels:
            problems.append('%s 的「界面」栏是空的（%r）⇒ 既没说在哪，也没说不在 App'
                            % (cid, ui_col))
            continue
        unknown = [lb for lb in labels if lb not in page_files]
        if unknown:
            problems.append('%s 声称在「%s」展示，但这些页面没登记源文件：%s'
                            ' ⇒ 要么补登记，要么把「界面」栏改成实话'
                            % (cid, ui_col, '、'.join(unknown)))
            continue
        toks = sorted(set(TOK.findall(str(src))))
        m_ep = EP.match(str(src))
        ep = m_ep.group(1) if m_ep else None
        fields = [t for t in toks if t != ep]
        if not fields:
            unable.append('%s（%s：只有端点名，没有字段名）' % (cid, ui_col))
            continue
        # 只认界面层真正读到的标识符（模型层声明、界面不读的字段不参与）。
        read_ids = [f for f in fields if any(norm(f) in t for t in ui.values())]
        if not read_ids:
            problems.append('%s 声称在「%s」展示，但**界面层一个标识符都没读**（%s）'
                            ' ⇒ 那条结论 App 界面根本没渲染（模型层声明了不算）'
                            % (cid, ui_col, '、'.join(fields)))
            continue
        checked += 1
        # 标识符命中的界面文件太多 ⇒ 钉不到具体卡片（判据只验到「那一页存在」）。
        # ⚠️ 数的是「**同时**读得到全部标识符」的文件 —— 那才是可能渲染它的文件。
        hit_files = set()
        for f, t in ui.items():
            if all(norm(x) in t for x in read_ids):
                hit_files.add(f)
        if len(hit_files) >= 3:
            weak.append('%s（标识符同时命中 %d 个界面文件）' % (cid, len(hit_files)))
        union = ''.join(page_text.get(lb, '') for lb in labels)
        missing = [x for x in read_ids if norm(x) not in union]
        if missing:
            where = []
            for f, t in sorted(ui.items()):
                hit = [x for x in missing if norm(x) in t]
                if hit:
                    where.append('%s(%s)' % (f, '、'.join(hit)))
            problems.append('%s 声称在「%s」展示，但这些标识符在那些页面的源文件里都读不到：%s'
                            ' ⇒ App 里真正渲染它的是：%s'
                            % (cid, ui_col, '、'.join(missing), '；'.join(where) or '(找不到)'))
        for lb in labels:
            if not any(norm(x) in page_text.get(lb, '') for x in read_ids):
                problems.append('%s 声称在「%s」展示，但「%s」那一页的源文件里**一个**标识符都读不到'
                                ' ⇒ 那一页其实没渲染它'
                                % (cid, ui_col, lb))

    if checked == 0:
        print('清单里没有一条能机检 ⇒ 这道闸门成了空壳（判据被绕过去了）')
        return 1

    if problems:
        print('清单的「界面」栏与 App 实际渲染对不上 —— %d 处：' % len(problems))
        for pr in problems:
            print('   ', pr)
        print('   ⇒ 正确改法只有两个：① 把真正渲染它的文件登记进那一页的文件集；')
        print('     ② 或者把「界面」栏改成实话。')
        print('   ⇒ ⚠️ **不许靠给「服务端」栏补字段名来转绿** —— 那是编造清单事实。')
        return 1

    print('清单的「界面」栏与 App 实际渲染对得上：%d 条可机检（页面确实渲染它）' % checked)
    if unable:
        print('另有 %d 条**无法机检**（「服务端」栏只有端点名，没有字段名 ⇒ '
              '判据验不了它 ⇒ 只能靠人读）：%s'
              % (len(unable), '；'.join(unable)))
    if weak:
        print('其中 %d 条的标识符命中 ≥3 个界面文件 ⇒ 判据只验到「那一页存在」，'
              '钉不到具体卡片：%s' % (len(weak), '；'.join(weak)))
    if exempt:
        print('另有 %d 条声明未在 App 展示（不归这道判据管）：%s'
              % (len(exempt), '、'.join(exempt)))
    return 0


if __name__ == '__main__':
    sys.exit(main())
