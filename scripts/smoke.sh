#!/usr/bin/env bash
# 项目健康冒烟测试——改了 api/ 或 compose 后必跑，全部通过才算部署成功。
# 用法：bash scripts/smoke.sh            （在本机，API 于 localhost:8090）
#       REMOTE_HOST=http://100.x.x.x:8090 bash scripts/smoke.sh   （远程验证）
# 退出码：0=全过 1=有失败（CI 可直接用）
set -uo pipefail
cd "$(dirname "$0")/.."

B="${REMOTE_HOST:-http://localhost:8090}"
# ⚠️ 必须去掉行尾的 \r：.env 在 Windows 上是 CRLF，`cut` 会把 \r 一起带进值里，
# 于是 Authorization 头变成 "Bearer xxx\r" → 401，后面每条断言都会假失败。
TOKEN=$(grep '^API_TOKEN=' .env | cut -d= -f2 | tr -d '\r')

# ⚠️ **必须显式指定 python 的 IO 编码 = UTF-8**（v0.99.1 修）。
#
# 本脚本有 **149 行含中文**，其中 7 处是「拿 JSON 里的中文值，与脚本里的中文常量比对」的断言。
# 而 Windows 上 python 的 `sys.stdin.encoding` 取**区域设置**（本机 = gbk / cp936）——
# curl 回来的 JSON 是 **UTF-8 字节** ⇒ 按 GBK 解码 ⇒
# `左前窗` 三个字被解成乱码（末尾还多出一个 U+FFFD 替换字符）⇒
# 与脚本常量（**源码**按 UTF-8 解码，是对的）**永远不相等**。
#
# ⇒ 后果是**两头都错**：
# - **假红**：车窗开着时（`open_windows` 非空）那条断言必挂 ⇒ 整个冒烟变红、禁止发版；
# - **假绿**：形如 `assert '某个中文短语' not in json值` 的断言，
#   乱码的 JSON 里「查不到」那个正常短语 ⇒ **永远通过** ⇒ 护栏形同虚设。
#
# ⚠️ 这个 bug 潜伏了很久且**几乎不发作**：那类断言大多在「值为空或空列表」时才走到比对，
# 平时一路绿灯。2026-11-01 凌晨车端遥测报「三扇窗开着」才第一次触发 ⇒ 冒烟 39/40。
#
# `scripts/client-gates.sh` 早就 export 了同一行（那边 364 行含中文，一直是对的）——
# 本脚本漏了 ⇒ 同一个仓库里两套脚本对同一件事的处理不一致。
export PYTHONIOENCODING=utf-8

PASS=0; FAIL=0
ok()   { PASS=$((PASS+1)); echo "  ✓ $1"; }
fail() { FAIL=$((FAIL+1)); echo "  ✗ $1"; }

echo "══ 冒烟测试 → $B ══"

# 1. 健康检查（免鉴权）
[ "$(curl -s -m 5 $B/healthz | grep -o ok)" = "ok" ] && ok "healthz" || fail "healthz"

# 2. 鉴权：无 token 必须 401
[[ "$(curl -s -o /dev/null -w '%{http_code}' -m 5 $B/api/v1/cars)" == "401" ]] \
  && ok "鉴权拒绝无 token" || fail "鉴权拒绝无 token"

# 3. 车辆列表
CARS=$(curl -s -m 5 -H "Authorization: Bearer $TOKEN" $B/api/v1/cars | python -c "import json,sys;print(len(json.load(sys.stdin)))" 2>/dev/null)
[[ "$CARS" -ge 1 ]] 2>/dev/null && ok "cars 列表（$CARS 台）" || fail "cars 列表"

# 4. 车况含胎压字段
S=$(curl -s -m 5 -H "Authorization: Bearer $TOKEN" $B/api/v1/cars/1/status)
echo "$S" | python -c "import json,sys;d=json.load(sys.stdin);assert 'tpms_fl' in d" 2>/dev/null \
  && ok "status 含 tpms 字段" || fail "status 含 tpms 字段"

# 4b. v0.7.0：服务端算好的告警判定字段（App 与 Hermes 推送脚本共用同一份口径）
echo "$S" | python -c "
import json,sys
d=json.load(sys.stdin)
for k in ('tpms_alert','tpms_alert_wheels','tpms_min_bar','tpms_max_bar','data_age_hours','data_stale'):
    assert k in d, 'missing '+k
assert isinstance(d['tpms_alert'], bool), 'tpms_alert must be bool'
assert isinstance(d['tpms_alert_wheels'], list), 'tpms_alert_wheels must be list'
assert d['tpms_min_bar'] < d['tpms_max_bar'], 'tpms range inverted'
assert d['data_age_hours'] >= 0, 'negative data age'" 2>/dev/null \
  && ok "status 含告警判定字段" || fail "status 含告警判定字段"

# 4c. v0.8.4：锁车状态（Tesla Fleet API）。
# 没配 Fleet API 凭据时 locked 必须是 null（未知），不能是 false（那会被误读成「没锁」）。
echo "$S" | python -c "
import json,sys
d=json.load(sys.stdin)
assert 'locked' in d, 'missing locked'
v=d['locked']
assert v is None or isinstance(v,bool), 'locked must be bool or null'
assert 'locked_at' in d, 'missing locked_at'
" 2>/dev/null \
  && ok "status 含 locked 字段（bool 或 null）" || fail "status 含 locked 字段（bool 或 null）"

# 4d. v0.8.5：Fleet API 实时胎压（Tesla Fleet API 的 vehicle_state）。
# 键必须存在；没配凭据 / 车休眠时值是 null（未知），不能缺键，也不能是 0。
echo "$S" | python -c "
import json,sys
d=json.load(sys.stdin)
for k in ('tpms_live_fl','tpms_live_fr','tpms_live_rl','tpms_live_rr'):
    assert k in d, 'missing '+k
    v=d[k]
    assert v is None or isinstance(v,(int,float)), k+' must be number or null'
assert 'tpms_live_at' in d, 'missing tpms_live_at'
" 2>/dev/null \
  && ok "status 含 tpms_live 实时胎压字段" || fail "status 含 tpms_live 实时胎压字段"

# 4e. v0.21.0：Fleet 是否配置 + 车端里程表。
# fleet_enabled 必须存在且是 bool —— App 靠它区分「没装这个功能」与「这会儿读不到」，
# 缺了这个字段，App 只能一律说「没读到」（车主会以为是车机故障）。
echo "$S" | python -c "
import json,sys
d=json.load(sys.stdin)
assert 'fleet_enabled' in d, 'missing fleet_enabled'
assert isinstance(d['fleet_enabled'], bool), 'fleet_enabled must be bool'
assert 'odometer_vehicle' in d, 'missing odometer_vehicle'
v=d['odometer_vehicle']
assert v is None or isinstance(v,(int,float)), 'odometer_vehicle must be number or null'
" 2>/dev/null \
  && ok "status 含 fleet_enabled 与车端里程表" || fail "status 含 fleet_enabled 与车端里程表"

# 4f. ⚠️ v0.77.0：开着哪几扇窗（推送引擎「车窗未关超时提醒」的事实源）。
# 三态必须分得开：null=不知道 / []=全关 / [...]=开着这些。
# 压成 [] 会让推送脚本把「这会儿没取到数据」误判成「用户刚把窗关上」，
# 于是「开着 29 分钟」的提醒在第 30 分钟凭空消失 —— 而车窗其实一直开着。
echo "$S" | python -c "
import json,sys
d=json.load(sys.stdin)
assert 'open_windows' in d, 'missing open_windows'
v=d['open_windows']
assert v is None or isinstance(v,list), 'open_windows must be list or null'
if v is not None:
    for name in v:
        assert name in ('左前窗','右前窗','左后窗','右后窗'), 'bad window name: '+str(name)
" 2>/dev/null \
  && ok "status 含 open_windows（三态：null=不知道 / []=全关）" || fail "status 含 open_windows"

# 4a. v0.89.0：空调开关的**双源合并**（ADR #24）——
# App 读顶层 is_climate_on，Hermes 读 cabin.climate_on ⇒ 必须永远是同一个值，
# 否则两个渠道会对「空调开着没有」给出相反的答案。
echo "$S" | python -c "
import json,sys
d=json.load(sys.stdin)
assert 'cabin' in d, 'missing cabin'
c=d['cabin']
assert isinstance(c,dict), 'cabin must be an object'
assert 'climate_on' in c, 'missing cabin.climate_on'
a=d.get('is_climate_on')
b=c.get('climate_on')
assert (a is None) == (b is None), 'is_climate_on and cabin.climate_on disagree on null'
if a is not None:
    assert a == b, 'is_climate_on=%r but cabin.climate_on=%r' % (a,b)
# 出处必须如实给出（telemetry / poll / 空）
assert 'climate_source' in c, 'missing cabin.climate_source'
assert c['climate_source'] in ('','telemetry','poll'), 'bad source: '+repr(c['climate_source'])
# 方向盘加热档位不能编中文档位名（官方没给范围）
wh=c.get('steering_wheel_heater') or {}
for bad in ('低档','中档','高档'):
    assert bad not in (wh.get('text') or ''), 'invented wheel-heater scale: '+bad
" 2>/dev/null \
  && ok "status 空调开关是双源合并后的同一个值（ADR #24）" || fail "status 空调开关双源合并"

# 5. 充电列表含损耗率
CH=$(curl -s -m 8 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/charges?limit=3")
echo "$CH" | python -c "import json,sys;d=json.load(sys.stdin);assert len(d)>0 and 'loss_percent' in d[0]" 2>/dev/null \
  && ok "charges 含 loss_percent" || fail "charges 含 loss_percent"

# 5a. v0.21.0：时间加权平均功率 + 会话级 is_dc。
# ① avg_power_kw_true 必须存在（按采样时长加权，不是按采样点数）；
# ② is_dc 必须是会话级判定 —— 用「电缆类型是 GB_AC 的会话绝不能是直流」来断言。
echo "$CH" | python -c "
import json,sys
d=json.load(sys.stdin)
assert 'avg_power_kw_true' in d[0], 'missing avg_power_kw_true'
assert 'is_dc' in d[0], 'missing is_dc'
bad=[x for x in d if x.get('cable_type')=='GB_AC' and x.get('is_dc')]
assert not bad, 'AC session misclassified as DC: '+str([x['id'] for x in bad])
" 2>/dev/null \
  && ok "charges 含时间加权功率且 is_dc 为会话级" || fail "charges 含时间加权功率且 is_dc 为会话级"

# 5b. v0.7.1：行程的充电关联字段（里程口径，不是时间窗）
# 旧口径 charges.date BETWEEN drives.start_date AND drives.end_date 恒为 false，
# 这里断言至少有一条行程能关联到充电，防止判据再次退化成恒 false。
DR=$(curl -s -m 8 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/drives?limit=200")
echo "$DR" | python -c "
import json,sys
d=json.load(sys.stdin)
assert len(d) > 0, 'empty drives'
for k in ('has_supercharger','charge_after_trip'):
    assert k in d[0], 'missing '+k
    assert isinstance(d[0][k], bool), k+' must be bool'
assert any(x['has_supercharger'] for x in d), 'no drive matched a DC charge'
assert any(x['charge_after_trip'] for x in d), 'no drive matched a charge'
" 2>/dev/null \
  && ok "drives 含充电关联字段（里程口径）" || fail "drives 含充电关联字段（里程口径）"

# 5b2. v0.21.0：**负能耗护栏**。
# 标定续航不降反升的行程会算出负的 wh_per_km（实测 11 条），
# 界面上会印出「能耗 −5.5 kWh/100km」这种物理上不可能的数。
# 现在服务端一律给 null，App 显示「—」。
echo "$DR" | python -c "
import json,sys
d=json.load(sys.stdin)
bad=[x['id'] for x in d if x.get('wh_per_km') is not None and x['wh_per_km'] <= 0]
assert not bad, 'negative wh_per_km: '+str(bad[:10])
" 2>/dev/null \
  && ok "drives 无负能耗（护栏生效）" || fail "drives 无负能耗（护栏生效）"

# 6. 统计三档都出 summary
for p in week month year; do
  curl -s -m 8 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/stats?period=$p" \
    | python -c "import json,sys;d=json.load(sys.stdin);assert d.get('summary');assert d.get('server_timezone'),'missing server_timezone'" 2>/dev/null \
    && ok "stats $p" || fail "stats $p"
done

# 7. 电池健康：铭牌容量口径
BAT=$(curl -s -m 5 -H "Authorization: Bearer $TOKEN" $B/api/v1/cars/1/battery)
NOM=$(grep '^NOMINAL_BATTERY_KWH=' .env | cut -d= -f2 | tr -d '\r')
echo "$BAT" | python -c "
import json,sys
d=json.load(sys.stdin)
assert d.get('nominal_capacity_kwh'), 'missing nominal'
assert abs(d['nominal_capacity_kwh'] - $NOM) < 0.01, 'nominal mismatch'
assert d.get('health_percent') and 50 < d['health_percent'] <= 100, 'health out of range'" 2>/dev/null \
  && ok "battery 铭牌口径（$NOM kWh）" || fail "battery 铭牌口径"

# 7b. ⚠️ v0.35.0：电池衰减判定（严格档 + t 检验 + 阶跃检测）
#
# 这条断言守的是本项目**最容易被悄悄改坏**的一个数：
# 「连续衰减速率」。它必须满足：
#   ① 只用**严格档**（end_soc == 100）的点；
#   ② 置信区间要么不含 0（显著）、要么明确标出跨过 0；
#   ③ **扣掉阶跃后的速率**不得比朴素速率更悲观（阶跃只会让朴素速率偏高）。
echo "$BAT" | python -c "
import json,sys
d=json.load(sys.stdin)['decay']
assert d, 'missing decay block'
assert d['n'] == d['strict_n'], 'decay must use strict tier only'
assert d['n'] >= 8, 'too few strict points: %s' % d['n']
assert d['excluded_n'] >= 0, 'bad excluded count'
assert d['span_km'] > 0, 'bad span'
# 朴素线性
assert d['naive_ci_lo'] <= d['naive_per_1000km'] <= d['naive_ci_hi'], 'naive ci does not bracket the estimate'
# 阶跃
if d['has_step']:
    assert d['step_ci_lo'] <= d['step_kwh'] <= d['step_ci_hi'], 'step ci does not bracket the estimate'
    assert d['r2_step'] >= d['r2_linear'], 'step model must fit at least as well'
    # 阶跃只会让朴素速率**偏悲观** —— 连续速率的绝对值不应大于朴素速率
    assert abs(d['underlying_per_1000km']) <= abs(d['naive_per_1000km']) + 1e-6, \
        'underlying rate must not be more pessimistic than the naive one'
    assert d['underlying_ci_lo'] <= d['underlying_per_1000km'] <= d['underlying_ci_hi'], 'underlying ci bad'
# 显著性标记必须与置信区间一致（跨过 0 就不该标显著）
if not d['naive_significant']:
    assert d['naive_ci_lo'] <= 0 <= d['naive_ci_hi'], 'naive significance flag disagrees with the CI'
# ⚠️ v0.41.0：**结论强度**必须自洽 —— 「detectable」是重承诺，必须两项稳健性检查都过
assert d.get('conclusion') in ('detectable', 'weak', 'not_detectable', 'insufficient'), \
    'bad conclusion: %s' % d.get('conclusion')
if d['conclusion'] == 'detectable':
    assert d['adjusted_significant'] and d['adjusted_ci_hi'] < 0, \
        'detectable requires the temperature-adjusted CI to exclude 0'
    assert d['leave_one_out_total'] > 0 and d['leave_one_out_significant'] == d['leave_one_out_total'], \
        'detectable requires every leave-one-out fit to stay significant'
# 气温模型：系数可正可负，但方差解释比例必须在 0~1
assert 'temp_per_c' in d and 'temp_r2' in d and 'temp_n' in d, 'missing temperature fields'
assert 0.0 <= d['temp_r2'] <= 1.0, 'temp_r2 out of range: %s' % d['temp_r2']
# 留一法：总数必须等于样本数（每次去掉一个点）
if d['n'] >= 9:
    assert d['leave_one_out_total'] == d['n'], \
        'leave_one_out_total %s != n %s' % (d['leave_one_out_total'], d['n'])
# ⚠️ v0.41.0：caveat 不得再出现旧的假断言「残差里大部分是充电时气温」
assert '残差里大部分是充电时气温' not in d.get('caveat', ''), \
    'caveat still claims most residual is temperature'
assert d.get('method') and d.get('caveat'), 'missing method/caveat'
" 2>/dev/null \
  && ok "battery 衰减判定（严格档 + 阶跃 + CI 自洽）" || fail "battery 衰减判定"

# 8. 静态图：PNG 且 Content-Type 正确
R=$(curl -s -o /tmp/smoke_map.png -w "%{http_code}|%{content_type}|%{size_download}" -m 15 \
  -H "Authorization: Bearer $TOKEN" \
  "$B/api/v1/app/staticmap?points=113.86%2C22.58%3B113.8674%2C22.572459")
[[ "$R" == 200\|image/png\|* ]] 2>/dev/null && [ "$(stat -c%s /tmp/smoke_map.png 2>/dev/null || echo 0)" -gt 10000 ] \
  && ok "staticmap PNG（$(echo $R | cut -d'|' -f3) B）" || fail "staticmap（$R）"

# 9. APK 分发：Content-Type 必须是 Android 包（v0.2.1 教训）
# ⚠️ v0.243.0：/apk/ 改为短时效签名 URL —— 先从 latest 拿带 exp+sig 的 apk_url。
APK_URL=$(curl -s -m 10 -H "Authorization: Bearer $TOKEN" "$B/api/v1/app/latest" | python -c "import json,sys; print(json.load(sys.stdin).get('apk_url',''))" 2>/dev/null)
case "$APK_URL" in http*) APK_FETCH="$APK_URL" ;; *) APK_FETCH="$B$APK_URL" ;; esac
CT=$(curl -sI -m 5 "$APK_FETCH" | grep -i content-type | tr -d '\r')
[[ "$CT" == *"vnd.android.package-archive"* ]] && ok "APK Content-Type 正确（签名 URL）" || fail "APK Content-Type（$CT）"
# 无签名 / 过期签名必须被拒（403）
UNSIGNED_CODE=$(curl -s -o /dev/null -w '%{http_code}' -m 5 "$B/apk/teslamate-app.apk")
[[ "$UNSIGNED_CODE" == "403" ]] && ok "APK 无签名被拒（403）" || fail "APK 无签名未被拒（HTTP $UNSIGNED_CODE）"
EXPIRED_URL=$(python -c "import sys,urllib.parse as u; p=u.urlparse(sys.argv[1]); q=u.parse_qs(p.query); q['exp']=['1']; print(u.urlunparse(p._replace(query=u.urlencode({k:v[0] for k,v in q.items()}))) )" "$APK_URL" 2>/dev/null || true)
if [ -n "$EXPIRED_URL" ]; then
  case "$EXPIRED_URL" in http*) EXP_FETCH="$EXPIRED_URL" ;; *) EXP_FETCH="$B$EXPIRED_URL" ;; esac
  EXP_CODE=$(curl -s -o /dev/null -w '%{http_code}' -m 5 "$EXP_FETCH")
  [[ "$EXP_CODE" == "403" ]] && ok "APK 过期签名被拒（403）" || fail "APK 过期签名未被拒（HTTP $EXP_CODE）"
fi

# 9b. v0.26.0~v0.29.0：新增端点全部要在线且字段齐全
# ⚠️ 这些端点是 v0.26.0~v0.29.0 新加的 —— 冒烟是本项目唯一的回归闸门，
# 新端点不进冒烟 = 改坏了没人知道。
RT=$(curl -s -m 20 -H "Authorization: Bearer $TOKEN" \
  "$B/api/v1/cars/1/route_profile?drive_ids=392,398,405&step_km=5")
echo "$RT" | python -c "
import json,sys
d=json.load(sys.stdin)
assert d.get('total_km',0) > 0, 'total_km must be > 0'
assert len(d.get('legs',[])) == 3, 'legs must be 3'
assert len(d.get('points',[])) > 5, 'too few points'
assert all(('km_offset' in l) and ('start_km' in l) for l in d['legs']), 'leg fields missing'
" 2>/dev/null \
  && ok "route_profile（整条路线剖面）" || fail "route_profile（整条路线剖面）"

DP=$(curl -s -m 30 -H "Authorization: Bearer $TOKEN" \
  "$B/api/v1/cars/1/driving_profile?limit=10&min_km=20")
echo "$DP" | python -c "
import json,sys
d=json.load(sys.stdin)
assert len(d.get('drives',[])) > 0, 'no drives'
p=d.get('params',{})
for k in ('hard_event_threshold_kmh_per_2s','over_speed_kph','night_start_hour','night_end_hour','min_distance_km'):
    assert k in p, 'params missing '+k
s=d.get('summary',{})
assert 'wh_per_km_median_gross' in s, 'missing gross median'
for drv in d['drives']:
    assert 0 <= drv['score'] <= 100, 'score out of range'
    assert 'wh_per_km_gross' in drv, 'missing wh_per_km_gross'
" 2>/dev/null \
  && ok "driving_profile（驾驶画像）" || fail "driving_profile（驾驶画像）"

SP=$(curl -s -m 10 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/stay_points?min_hours=3")
echo "$SP" | python -c "
import json,sys
d=json.load(sys.stdin)
pts=d.get('points',[])
assert len(pts) > 0, 'no stay points'
for p in pts:
    assert p['visits'] >= 1, 'visits must be >= 1'
    assert p['total_hours'] >= p['max_hours'] - 0.01, 'total < max'
" 2>/dev/null \
  && ok "stay_points（常驻点）" || fail "stay_points（常驻点）"

EP=$(curl -s -m 40 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/energy_profile")
echo "$EP" | python -c "
import json,sys
d=json.load(sys.stdin)
bands=d.get('bands',[])
assert len(bands) >= 5, 'too few bands'
assert d.get('best_band') is not None, 'missing best_band'
for b in bands:
    assert 'wh_per_km_gross' in b, 'missing gross'
    assert b['wh_per_km_gross'] > 0, 'gross must be > 0'
    assert b['min_kph'] <= b['max_kph'] or b['max_kph'] == 0, 'band range inverted'
" 2>/dev/null \
  && ok "energy_profile（能耗-车速曲线）" || fail "energy_profile（能耗-车速曲线）"

CM=$(curl -s -m 10 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/stats?period=calendar_month")
echo "$CM" | python -c "
import json,sys
d=json.load(sys.stdin)
assert d.get('granularity') == 'day', 'calendar_month must be daily'
assert len(d.get('buckets',[])) >= 1, 'no buckets'
assert d.get('summary'), 'no summary'
" 2>/dev/null \
  && ok "stats calendar_month（自然月）" || fail "stats calendar_month（自然月）"

# 10. cost_summary period=today（v0.30.0：今天窗口不能是全量）
CS=$(curl -s -m 15 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/cost_summary?period=today")
echo "$CS" | python -c "
import json,sys
d=json.load(sys.stdin)
for k in ('dc_used_kwh','ac_used_kwh','home_used_kwh','dc_sessions','ac_sessions','home_sessions'):
    assert k in d, 'missing '+k
# 「今天」必须是**今天**：全库 87 天的直流约 961 度，
# 若今天没有充电就必须接近 0 —— 超过 200 说明又退化成全量窗口了。
assert d['dc_used_kwh'] < 200, 'period=today returned a full-range total'
" 2>/dev/null \
  && ok "cost_summary period=today（今天窗口，不是全量）" || fail "cost_summary period=today"

# 11. 未知 period 必须 400（不能默默夹到最宽窗口 —— 越界要报错）
CODE=$(curl -s -o /dev/null -w '%{http_code}' -m 10 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/cost_summary?period=bogus")
[[ "$CODE" == "400" ]] && ok "cost_summary 未知 period → 400" || fail "cost_summary 未知 period → 400 (实际 $CODE)"

# 12. energy_profile：平均能耗的分母必须与分子同源
echo "$EP" | python -c "
import json,sys
d=json.load(sys.stdin)
ck=d.get('covered_km')
assert ck is not None, 'missing covered_km'
assert 0 < ck <= d['total_km'] + 1, 'covered_km out of range'
assert d['overall_wh_per_km_gross'] > 0, 'gross must be > 0'
" 2>/dev/null \
  && ok "energy_profile covered_km（分子分母同源）" || fail "energy_profile covered_km"
# 13. 地点归一：同一地点必须只有一个名字 + 有稳定的 place_key（v0.31.0）
CH=$(curl -s -m 15 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/charges?limit=200")
echo "$CH" | python -c "
import json,sys
d=json.load(sys.stdin)
assert d, 'no charges'
# ⚠️ **v0.160.0 就地订正**（原来那两行断言**对全新地点太死**）：
#   原来无条件要求「每条充电都有 place_key 与 place」。
#   实测（2026-11-14）：车刚开到**全新地点**（地址还没被 TeslaMate 解析出来）
#   ⇒ 服务端**给不出**名字、也给不出归一后的 key ⇒ 两条都是 null ⇒ 断言报红。
#   ⚠️ 这不是「归一坏了」：**没有名字就没有可归一的东西**（服务端不编名字 ✔）。
#   ⇒ 真实的不变式是：**有名字的**充电必有 key，且**一个 key 只对应一个名字**；
#     没有名字的那条，name 与 key **必须同时为空**（不能半截）。
for c in d:
    if c.get('place') is None:
        assert c.get('place_key') is None, 'place missing but place_key present: %s' % c.get('place_key')
        continue
    assert c.get('place_key'), 'missing place_key for a named charge'
# 归一后同一个 key 只能对应一个显示名
m = {}
for c in d:
    m.setdefault(c['place_key'], set()).add(c['place'])
bad = {k: v for k, v in m.items() if len(v) > 1}
assert not bad, 'place_key maps to multiple names: %s' % list(bad.items())[:3]
# v0.40.0：place_label 不得含**连续空格**
# ⚠️ display_name 的格式是「G210 , 车河镇」—— 第二段自带前导空格，
#    拼接时忘了 btrim ⇒ 「G210␣␣车河镇」两个空格。
dbl = [c['place_label'] for c in d if c.get('place_label') and '  ' in c['place_label']]
assert not dbl, 'place_label has double space: %s' % dbl[:5]
" 2>/dev/null \
  && ok "charges place_key 地点归一（一地一名 + 无双空格）" || fail "charges place_key 地点归一"

# 14. 充电实测口径（v0.31.0）：折算高估 +33%~185%，必须给实测值
echo "$CH" | python -c "
import json,sys
d=json.load(sys.stdin)
for c in d:
    assert 'measured_minutes_to_80' in c, 'missing measured_minutes_to_80'
    assert 'measured_from_soc' in c, 'missing measured_from_soc'
    assert 'measured_unavailable_reason' in c, 'missing measured_unavailable_reason'
    m = c['measured_minutes_to_80']
    if m is not None:
        assert 0 < m <= 600, 'measured minutes out of range: %s' % m
        assert c['measured_from_soc'] is not None, 'measured without from_soc'
        assert c['measured_from_soc'] < 80, 'measured from_soc >= 80'
" 2>/dev/null \
  && ok "charges 实测口径（measured_minutes_to_80）" || fail "charges 实测口径"

# 15. 每公里成本的双分母（v0.31.0）：遥测断档会让两者不等
CSY=$(curl -s -m 20 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/cost_summary?period=year")
echo "$CSY" | python -c "
import json,sys
d=json.load(sys.stdin)
assert 'km_drives' in d and 'km_odometer' in d, 'missing dual denominator'
assert d['km_drives'] >= 0 and d['km_odometer'] >= 0, 'negative km'
assert d['km_odometer'] >= d['km_drives'], 'odometer span must be >= drives distance'
" 2>/dev/null \
  && ok "cost_summary 双分母（每公里成本区间）" || fail "cost_summary 双分母"

# 16. /stats 的 period 白名单必须与 cost_summary 一致
SB=$(curl -s -o /dev/null -w '%{http_code}' -m 10 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/stats?period=bogus")
[[ "$SB" == "400" ]] && ok "stats 未知 period → 400" || fail "stats 未知 period → 400 (实际 $SB)"

# 17. route_profile 必须带爬升（v0.31.0）
RP=$(curl -s -m 30 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/route_profile?drive_ids=198,240,188&step_km=5")
echo "$RP" | python -c "
import json,sys
d=json.load(sys.stdin)
assert 'ascent_m' in d and 'descent_m' in d, 'missing ascent/descent'
assert d['ascent_m'] >= 0 and d['descent_m'] >= 0, 'negative ascent'
for l in d.get('legs', []):
    assert 'ascent_m' in l and 'descent_m' in l, 'leg missing ascent'
" 2>/dev/null \
  && ok "route_profile 爬升（ascent/descent）" || fail "route_profile 爬升"
# 18. 客户端回归闸门（文案禁星号 + 电量环几何金标准）
# ⚠️ 本项目**没有** JVM 单测（app-android 无 src/test / src/androidTest），
# 这两条脚本闸门是唯一能挡住客户端文案/几何回归的机制。
if bash scripts/client-gates.sh > /tmp/client-gates.log 2>&1; then
  ok "客户端闸门（文案 + 几何）"
  grep -E '✓' /tmp/client-gates.log | sed 's/^/    /'
else
  fail "客户端闸门"
  cat /tmp/client-gates.log | sed 's/^/    /'
fi
# 18b. ⚠️ v0.37.0：客户端 JVM 单元测试
#
# 这个项目以前**没有任何客户端单测** —— 前 22 轮评审全靠人眼评审 + 手工复算。
# v0.37.0 的第一批单测当场抓到折叠态仍用「插枪电量」当「到站电量」的真 bug。
# 没有本地构建目录时（远程验证场景）自动跳过，不算失败。
if bash scripts/unit-tests.sh > /tmp/unit-tests.log 2>&1; then
  ok "客户端 JVM 单元测试"
  grep -E '✓|跳过' /tmp/unit-tests.log | sed 's/^/    /'
else
  fail "客户端 JVM 单元测试"
  cat /tmp/unit-tests.log | sed 's/^/    /'
fi
# 18c. ⚠️ v0.40.0：服务端闸门（Go 语法 + 密钥扫描）
#
# ⚠️ 这个项目的前 23 轮**服务端从没有过任何自动闸门** ——
# 改完 api/ 只有「跑一次冒烟」，而冒烟查的是运行时行为。
# 结果 2026-10-25 这一轮连续踩了 5 次「Go raw string 里出现反引号」，
# 每次都要等容器构建失败才暴露（构建在流程末尾）。
# 现在 `gofmt -e` 秒级解析，raw string 被截断必然报错。
if bash scripts/server-gates.sh > /tmp/server-gates.log 2>&1; then
  ok "服务端闸门（Go 语法 + 密钥扫描）"
  grep -E '✓' /tmp/server-gates.log | sed 's/^/    /'
else
  fail "服务端闸门"
  cat /tmp/server-gates.log | sed 's/^/    /'
fi
# 18d. ⚠️ v0.77.0：主动通知引擎自测（告警风暴 / 状态丢失 / 恢复闭环 / 未锁车超时）
#
# ⚠️ 这个项目的推送脚本是**唯一有状态**的一环，
# 而它的价值全在「什么时候推、什么时候不推」上 ——
# 正常运行时几乎测不出来（得先让服务挂掉、再恢复、再让车解锁半小时）。
# 所以它有独立的桩驱动自测：喂 JSON 车况、跑独立进程、从日志里数推了几条。
#
# 本机没有 pwsh 时跳过（远程验证场景）。
if command -v pwsh >/dev/null 2>&1; then
  if pwsh -NoProfile -File scripts/watch-car-selftest.ps1 > /tmp/watch-selftest.log 2>&1; then
    ok "推送引擎自测（风暴 / 状态丢失 / 恢复闭环 / 未锁车超时）"
    grep -E '✓' /tmp/watch-selftest.log | tail -3 | sed 's/^/    /'
  else
    fail "推送引擎自测"
    cat /tmp/watch-selftest.log | sed 's/^/    /'
  fi
else
  ok "推送引擎自测跳过（本机无 pwsh）"
fi

# 19. 爬升能耗系数（v0.33.0）：系数的物理自洽性是硬指标
CM2=$(curl -s -m 180 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/climb_model?min_km=20")
echo "$CM2" | python -c "
import json,sys
d=json.load(sys.stdin)

# ── 标定法口径（客户端唯一该用的那套）────────────────────────────
# ⚠️ v0.34.0（第 21 轮口径审计 P0-2 + 独立复算）：
# 旧的「物理自洽」闸门（0.60 < eta_up <= 1.0）建立在
# 「drives.ascent 是物理高差」的假设上 —— 独立复算的**能量自洽性**显示它**不是**：
# 被审计段算出 142%（>100%，物理不可能）。
# 所以 eta 不能当物理效率，系数只能当**经验标定值**。
# 闸门改成：**口径 + 样本量 + 拟合优度 + 置信区间宽度 + 基准坡度**。
assert d.get('basis') == 'calib_net', 'basis must be calib_net: %s' % d.get('basis')
c_up = d['c_up_calib_net_wh_per_m']; c_dn = d['c_regen_calib_net_wh_per_m']
assert c_up > 0, 'c_up_calib_net must be positive: %s' % c_up
assert c_dn < 0, 'c_dn_calib_net must be negative (more descent -> lower net): %s' % c_dn
n = d['n_calib']; assert n >= 30, 'too few calib drives: %s' % n
r2 = d['r2_calib']; assert r2 >= 0.70, 'calib r2 too low: %s' % r2
se_up = d['c_up_calib_net_se']; se_dn = d['c_regen_calib_net_se']
assert se_up > 0 and se_dn > 0, 'missing standard errors'
ci = d['c_up_calib_net_ci95']; assert len(ci) == 2 and ci[0] < c_up < ci[1], 'bad ci95: %s' % ci
half = (ci[1] - ci[0]) / 2.0
assert half / c_up < 0.30, 'c_up ci95 too wide: +-%.1f%%' % (half / c_up * 100)
tg = d['typical_grade']; assert len(tg) >= 1, 'missing typical_grade'
for t in tg:
    assert t['n'] >= 2, 'typical_grade bucket with too few samples: %s' % t
    assert t['grade_up_typ_m_per_km'] >= 0 and t['grade_down_typ_m_per_km'] >= 0, 'negative typical grade'
assert d.get('caveat'), 'missing caveat'

# ── 车轮功率口径（仅作物理交叉核对，客户端不用）────────────────────
old_up = d['c_up_wh_per_m']; old_regen = d['c_regen_wh_per_m']
assert 3.0 < old_up < 9.0, 'wheel-caliber c_up out of range: %s' % old_up
assert 1.0 < old_regen < 6.0, 'wheel-caliber c_regen out of range: %s' % old_regen
assert d['n_drive'] >= 30, 'too few drives: %s' % d['n_drive']
assert d['conservative_c_regen'] > 0, 'conservative c_regen must be positive'
assert d['conservative_c_regen'] <= old_regen + 0.01, 'conservative must not exceed fitted'
" 2>/dev/null \
  && ok "climb_model（标定法 delta 系数 + 口径守卫 + CI）" || fail "climb_model（爬升能耗系数）"
# 20. 自更新元数据
L=$(curl -s -m 5 -H "Authorization: Bearer $TOKEN" $B/api/v1/app/latest)
echo "$L" | python -c "import json,sys;d=json.load(sys.stdin);assert d['version_code'].isdigit()" 2>/dev/null \
  && ok "app/latest 元数据" || fail "app/latest 元数据"

# 21. 用户反馈（v1.00.0）：提交 → 读回 → 改状态 → **清理**
#
# ⚠️ 这条会**真的写一条反馈** ⇒ 测完必须删掉 ——
#    否则用户的反馈列表里会多一条「冒烟测试」，
#    而那是最容易让人以为「真出问题了」的一种噪音。
FB=$(curl -s -m 10 -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"message":"【冒烟】用户反馈链路自测","screen":"冒烟","app_version":"0.100.0","source":"smoke"}' \
  "$B/api/v1/feedback")
FBID=$(echo "$FB" | python -c "import json,sys;d=json.load(sys.stdin);print(d.get('id') or 0)" 2>/dev/null)
if [ "${FBID:-0}" -gt 0 ]; then
  LIST=$(curl -s -m 10 -H "Authorization: Bearer $TOKEN" "$B/api/v1/feedback?limit=50")
  echo "$LIST" | python -c "
import json,sys
d=json.load(sys.stdin)
items=d.get('items') or []
assert d.get('total') == len(items), 'total 与 items 长度对不上: %s vs %s' % (d.get('total'), len(items))
hit=[i for i in items if i.get('id')==$FBID]
assert hit, '刚提交的那条反馈没出现在列表里'
assert hit[0].get('status')=='new', '新反馈的状态应是 new: %s' % hit[0].get('status')
assert hit[0].get('message'), '反馈正文为空'
assert 'screen' in hit[0] and 'app_version' in hit[0], '反馈缺上下文字段'
" 2>/dev/null \
    && ok "用户反馈：提交 → 读回（新条目在列表里、状态 new、上下文齐）" || fail "用户反馈：提交 → 读回"

  # ⚠️ v0.101.0：状态是**四态**（new / doing / skip / done）——
  #    旧两态里的 'handled' 现在**不认了**（会被 400 拒掉）。
  curl -s -m 10 -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
    -d '{"status":"done"}' "$B/api/v1/feedback/$FBID/status" \
    | python -c "import json,sys;d=json.load(sys.stdin);assert d.get('status')=='done', d" 2>/dev/null \
    && ok "用户反馈：标记已修好（done）" || fail "用户反馈：标记已修好（done）"

  # 状态非法必须被拒（400），不能默默改成别的
  SB2=$(curl -s -o /dev/null -w '%{http_code}' -m 10 -X POST -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' -d '{"status":"handled"}' "$B/api/v1/feedback/$FBID/status")
  [[ "$SB2" == "400" ]] && ok "用户反馈：非法状态被拒（400）" || fail "用户反馈：非法状态被拒（实际 $SB2）"

  # ⚠️ **skip 必须写理由** —— 不处理而不说理由 = 把判断藏起来 ⇒ 下一轮还会重纠结
  SB4=$(curl -s -o /dev/null -w '%{http_code}' -m 10 -X POST -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' -d '{"status":"skip"}' "$B/api/v1/feedback/$FBID/status")
  [[ "$SB4" == "400" ]] && ok "用户反馈：skip 不写理由被拒（400）" || fail "用户反馈：skip 不写理由被拒（实际 $SB4）"
  SB5=$(curl -s -o /dev/null -w '%{http_code}' -m 10 -X POST -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' -d '{"status":"skip","note":"这是既有限制，不是缺陷"}' \
    "$B/api/v1/feedback/$FBID/status")
  [[ "$SB5" == "200" ]] && ok "用户反馈：skip 带理由被记下（200）" || fail "用户反馈：skip 带理由（实际 $SB5）"
else
  fail "用户反馈：提交（拿不到 id）"
fi

# 空内容必须被拒（400）：空反馈是误触，不该进库
SB3=$(curl -s -o /dev/null -w '%{http_code}' -m 10 -X POST -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{"message":"   "}' "$B/api/v1/feedback")
[[ "$SB3" == "400" ]] && ok "用户反馈：空内容被拒（400）" || fail "用户反馈：空内容被拒（实际 $SB3）"

# 21b. 用户反馈的**截图**（v0.101.0）：上传 → 取回字节一致 → 假图片被拒 → 清理文件
#
# ⚠️ 这里真的传了一张图 ⇒ 测完要把**文件**也删掉
#    （只删 DB 那一行的话，media/feedback/ 会越攒越多）。
if [ "${FBID:-0}" -gt 0 ]; then
  FBID="$FBID" python - > /tmp/fbimg.out 2>&1 <<'PYEOF'
import io, json, os, sys, urllib.error, urllib.request, uuid, zlib

try:
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
except Exception:
    pass

API = "http://127.0.0.1:8090"
FID = int(os.environ["FBID"])
TOKEN = ""
for line in io.open(".env", encoding="utf-8-sig"):
    if line.startswith("API_TOKEN="):
        TOKEN = line.split("=", 1)[1].strip()
        break
H = {"Authorization": "Bearer " + TOKEN}


def req(method, path, data=None, headers=None):
    h = dict(H)
    if headers:
        h.update(headers)
    r = urllib.request.Request(API + path, data=data, headers=h, method=method)
    try:
        with urllib.request.urlopen(r, timeout=20) as resp:
            return resp.status, resp.read(), resp.headers.get("Content-Type")
    except urllib.error.HTTPError as e:
        return e.code, e.read(), e.headers.get("Content-Type")


def png(w=48, h=48):
    raw = b"".join(b"\x00" + bytes((10, 120, 200)) * w for _ in range(h))

    def chunk(tag, data):
        c = tag + data
        return (len(data).to_bytes(4, "big") + c +
                (zlib.crc32(c) & 0xFFFFFFFF).to_bytes(4, "big"))

    return (b"\x89PNG\r\n\x1a\n" +
            chunk(b"IHDR", w.to_bytes(4, "big") + h.to_bytes(4, "big") + bytes([8, 2, 0, 0, 0])) +
            chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))


def multipart(filename, content, ctype="image/png"):
    b = "----b" + uuid.uuid4().hex
    body = (
        ("--%s\r\n" % b).encode() +
        ('Content-Disposition: form-data; name="image"; filename="%s"\r\n' % filename).encode() +
        ("Content-Type: %s\r\n\r\n" % ctype).encode() + content + b"\r\n" +
        ("--%s--\r\n" % b).encode()
    )
    return body, "multipart/form-data; boundary=" + b


data = png()
mp, ct = multipart("shot.png", data)
st, body, _ = req("POST", "/api/v1/feedback/%d/image" % FID, mp, {"Content-Type": ct})
assert st == 200, "上传图片失败 HTTP %s: %s" % (st, body[:200])
fb = json.loads(body)
assert fb.get("image_url"), "上传后没有 image_url"
assert fb.get("image_path", "").endswith(".png"), "image_path 不是我们生成的名字: %r" % fb.get("image_path")

st, got, ctype = req("GET", "/api/v1/feedback/%d/image" % FID)
assert st == 200, "取图失败 HTTP %s" % st
assert got == data, "取回的字节与上传的不一致"
assert (ctype or "").startswith("image/png"), "Content-Type 不对: %r" % ctype

mp, ct = multipart("evil.png", "这不是图片，只是一段文字".encode("utf-8"))
st, body, _ = req("POST", "/api/v1/feedback/%d/image" % FID, mp, {"Content-Type": ct})
assert st == 400, "假图片应当被拒，实际 HTTP %s" % st

# 清理文件（DB 那一行由外层 psql 删）
for name in os.listdir(os.path.join("media", "feedback")) if os.path.isdir(os.path.join("media", "feedback")) else []:
    if name.startswith(str(FID) + "."):
        os.remove(os.path.join("media", "feedback", name))
print("ok")
PYEOF
  if [ $? -eq 0 ]; then
    ok "用户反馈：截图上传 / 取回字节一致 / 假图被拒 / 文件已清理"
  else
    fail "用户反馈：截图"
    cat /tmp/fbimg.out | sed 's/^/    /'
  fi
fi
# ⚠️ 清理：把冒烟写的那条删掉（别给用户列表留噪音）
PU=$(grep '^POSTGRES_USER=' .env | cut -d= -f2 | tr -d '\r')
PD=$(grep '^POSTGRES_DB=' .env | cut -d= -f2 | tr -d '\r')
if command -v docker >/dev/null 2>&1 && [ -n "${FBID:-0}" ] && [ "$FBID" != "0" ]; then
  docker exec -i teslamate-database-1 psql -U "$PU" -d "$PD" -c "DELETE FROM tm_user_feedback WHERE id = $FBID" >/dev/null 2>&1 \
    && ok "用户反馈：冒烟数据已清理" || fail "用户反馈：冒烟数据清理失败（用户列表里会多一条）"
fi
# 18. v0.108.0 / v0.110.0：充电统计的**四个区间**（7d / 30d / month / all）
#
# ⚠️ 断言的是**结构与不变量**，不是某个具体数（数据天天在变）：
#   · 区间键与顺序固定 —— App 的分段控件与 Hermes 的工具都按 key 取；
#   · **滚动窗口**必须单调（近 7 天 ≤ 近 30 天 ≤ 全部）—— 窗口算错就会出现反比；
#   · ⚠️ **自然月（month）不与「30 天」比**：自然月最长 31 天 ⇒
#     月末时它的场次可能**多于**近 30 天 ⇒ 那不是 bug（两者口径不同，见 ADR #40）；
#     只断言它 ≤「全部」。
#   · 「全部」不能少于列表端点能返回的场次（那是**静默截断**的历史）；
#   · 每个区间的字段齐全（少一个 ⇒ App 静默拿默认值）。
CS2=$(curl -s -m 15 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/charge_stats")
CH2=$(curl -s -m 15 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/charges?limit=200")
echo "$CS2|$CH2" | python -c "
import json,sys
stats_raw, charges_raw = sys.stdin.read().split('|', 1)
d = json.loads(stats_raw)
cl = json.loads(charges_raw)
assert d.get('server_timezone'), 'missing server_timezone'
rs = d.get('ranges') or []
assert [r.get('key') for r in rs] == ['7d', '30d', 'month', 'all'], '区间键/顺序不对: %s' % [r.get('key') for r in rs]
by = {r.get('key'): r.get('count') for r in rs}
assert by['7d'] <= by['30d'] <= by['all'], '滚动窗口必须单调: %s' % by
assert by['month'] <= by['all'], '自然月不能多于全部: %s' % by
assert by['all'] >= len(cl), '「全部」(%s) 少于列表能返回的场次 (%s) ⇒ 那是截断的历史' % (by['all'], len(cl))
for r in rs:
    for k in ('count','total_kwh','dc_kwh','dc_count','dc_avg_min','ac_kwh','ac_count','ac_avg_min','window_start','window_end'):
        assert k in r, '区间 %s 缺字段 %s' % (r.get('key'), k)
" 2>/dev/null \
  && ok "charge_stats 四个区间（键/顺序 + 滚动窗口单调 + 「全部」不截断 + 字段齐全）" || fail "charge_stats 四个区间"

# 18a. v0.241.0：**充电账单**（`/api/v1/cars/{id}/charge_cost`）—— 这个端点以前**不在冒烟里**。
#
# ⚠️ 为什么必须补：它是「这段时间充电花了多少钱」的唯一出口（App 的账单卡与飞书
#    都读它）⇒ 改坏了**没有任何判据会红**（App 上只是那张卡读不出来）。
# ⚠️ 断言的是**结构与不变量**（金额天天在变）：
#    · 四个窗口的键与顺序固定（App 的分段控件按 key 取）；
#    · sessions = billable + unknown（不许有「既不算钱也说不清」的场次）；
#    · **没有可记账场次 ⇒ 不给金额**（null），不印成 0 元（反幻觉）；
#    · 服务端渲染好的标题 / 正文 / 口径都在（ADR #41：文案只有服务端一份）。
CC=$(curl -s -m 15 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/charge_cost?window=week")
echo "$CC" | python -c "
import json,sys
d=json.load(sys.stdin)
assert d.get('window_key') == 'week', 'window_key 不对: %r' % d.get('window_key')
assert d.get('window_label'), '缺 window_label'
assert d.get('server_timezone'), '缺 server_timezone'
for k in ('sessions','billable_sessions','unknown_sessions','windows','session_list','summary','caveat','title','body','currency'):
    assert k in d, 'charge_cost 缺字段 '+k
assert [w.get('key') for w in d['windows']] == ['week','last_week','month','last_month'], \
    '四个窗口的键/顺序不对: %s' % [w.get('key') for w in d['windows']]
assert d['sessions'] == d['billable_sessions'] + d['unknown_sessions'], \
    'sessions 与 billable+unknown 对不上: %r' % d
assert d['sessions'] >= len(d['session_list']), 'sessions 少于列出的场次（说明数字与清单不同源）'
if d['billable_sessions'] == 0:
    assert d['total_cost_yuan'] is None, '没有可记账场次却给了金额'
    assert d['total_kwh'] is None, '没有可记账场次却给了度数'
else:
    assert d['total_cost_yuan'] is not None and d['total_kwh'] is not None, '有可记账场次却不给金额/度数'
" 2>/dev/null \
  && ok "charge_cost 本周（四窗口键序 + 场次自洽 + 没有样本就不给数 + 文案齐）" || fail "charge_cost 本周"

# 自然月那一档也要能取（口径与「本周」不同：自然月不是滚动 30 天 · ADR #40）。
CCM=$(curl -s -m 15 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/charge_cost?window=month")
echo "$CCM" | python -c "
import json,sys
d=json.load(sys.stdin)
assert d.get('window_key') == 'month', '自然月的 window_key 不对: %r' % d.get('window_key')
assert d.get('window_start') and d.get('window_end'), '缺窗口边界'
" 2>/dev/null \
  && ok "charge_cost 自然月" || fail "charge_cost 自然月"

# 18b. v0.241.0：**可配置的告警阈值**（`/api/v1/thresholds`）—— 这个端点也以前**不在冒烟里**。
#
# ⚠️ 为什么必须补：阈值决定**什么时候报警**，而它的写入口只有 App 设置页
#    ＋ 现在新增的批量端点 ⇒ 改坏了车主只能发现「告警不响了」。
# ⚠️ 断言四件事：
#    ① **10 项**（8 个告警阈值 ＋ 未锁车 / 车窗未关的提醒时长）；
#    ② 每一项都有**中文名**（App 原样印它；缺了或等于键名 ⇒ 车主看不懂）；
#    ③ 里外一致：`push_timeouts` 与 items 里那两个键**同一个值**；
#    ④ 批量写入**一次写两项**能生效、能改回来；越界时**拒收文案说中文名**且不落库。
TH=$(curl -s -m 10 -H "Authorization: Bearer $TOKEN" "$B/api/v1/thresholds")
echo "$TH" | python -c "
import json,sys
d=json.load(sys.stdin)
items=d.get('items') or []
assert len(items) == 10, '可配置阈值应该是 10 项，实际 %d 项' % len(items)
keys=[i.get('key') for i in items]
for k in ('unlock_timeout_minutes','window_timeout_minutes'):
    assert k in keys, '缺 '+k+' ⇒ 那两个提醒时长还没进可配置表'
for i in items:
    k=i.get('key'); lab=i.get('label')
    assert lab, '阈值 %s 没有中文名（App 要印它）' % k
    assert lab != k, '阈值 %s 的中文名就是键名（车主看不懂）' % k
    assert i.get('note'), '阈值 %s 没有说明' % k
    assert i.get('min') <= i.get('value') <= i.get('max'), '阈值 %s 的生效值不在范围内' % k
by={i['key']: i['value'] for i in items}
pt=d.get('push_timeouts') or {}
assert pt.get('unlock_minutes') == by['unlock_timeout_minutes'], 'push_timeouts 与 items 的未锁车阈值不一致'
assert pt.get('window_minutes') == by['window_timeout_minutes'], 'push_timeouts 与 items 的车窗阈值不一致'
" 2>/dev/null \
  && ok "thresholds 10 项（中文名齐 + push_timeouts 与 items 同值）" || fail "thresholds 10 项"

# 18c. 批量写入：**一次请求写两项**（成对改动不再需要分两次）＋ 立刻改回来。
#
# ⚠️ 只把「提醒时长」＋1 分钟再改回：语义上无害（提醒晚 1 分钟），而它能证明
#    「一次判定、一次落库」这条路真的通（服务端 200 ＋ 回读生效 ＋ 能还原）。
UN=$(echo "$TH" | python -c "import json,sys;print(int(json.load(sys.stdin)['push_timeouts']['unlock_minutes']))" 2>/dev/null)
WN=$(echo "$TH" | python -c "import json,sys;print(int(json.load(sys.stdin)['push_timeouts']['window_minutes']))" 2>/dev/null)
if [ -n "$UN" ] && [ -n "$WN" ]; then
  # 上界是 1440 ⇒ 到顶了就往下探一格（别拿越界值当探针，那测的是拒收不是写入）。
  # ⚠️ 变量名带 TH_ 前缀：本脚本后面还有一个 `PU`（POSTGRES_USER）—— 同名会把它覆盖成
  #    一个数字 ⇒ psql 报 `role "31" does not exist`（v0.241.0 实测踩到）。
  TH_P1="$UN"; [ "$TH_P1" -ge 1440 ] && TH_P1=$((UN-1)) || TH_P1=$((UN+1))
  TH_P2="$WN"; [ "$TH_P2" -ge 1440 ] && TH_P2=$((WN-1)) || TH_P2=$((WN+1))
  BG=$(curl -s -m 10 -X PUT -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
    -d "{\"values\":{\"unlock_timeout_minutes\":$TH_P1,\"window_timeout_minutes\":$TH_P2}}" \
    "$B/api/v1/thresholds")
  echo "$BG" | TH_P1="$TH_P1" TH_P2="$TH_P2" python -c "
import json,os,sys
d=json.load(sys.stdin)
assert len(d.get('items') or []) == 10, '批量写入后应仍返回 10 项'
by={i['key']: i['value'] for i in d['items']}
assert by['unlock_timeout_minutes'] == float(os.environ['TH_P1']), '未锁车阈值没写进去'
assert by['window_timeout_minutes'] == float(os.environ['TH_P2']), '车窗阈值没写进去'
" 2>/dev/null \
    && ok "thresholds 批量写入（一次写两项，回读生效）" || fail "thresholds 批量写入"
  # 改回原值（**必须还原**：别把冒烟探针留在车主的配置里）。
  RG=$(curl -s -m 10 -X PUT -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
    -d "{\"values\":{\"unlock_timeout_minutes\":$UN,\"window_timeout_minutes\":$WN}}" \
    "$B/api/v1/thresholds")
  echo "$RG" | UN="$UN" WN="$WN" python -c "
import json,os,sys
d=json.load(sys.stdin)
by={i['key']: i['value'] for i in d['items']}
assert by['unlock_timeout_minutes'] == float(os.environ['UN']), '没还原未锁车阈值'
assert by['window_timeout_minutes'] == float(os.environ['WN']), '没还原车窗阈值'
" 2>/dev/null \
    && ok "thresholds 批量写入后已还原" || fail "thresholds 还原（车主配置可能被改动！）"
else
  fail "thresholds 批量写入（取不到当前提醒时长）"
fi

# 18d. 拒收文案必须是**中文名**（不出现英文键名），而且**不落库**。
#
# ⚠️ 正文与状态码**一次取回**（同一行用 | 分隔）：不要走 `-o /tmp/...` ——
#    Git Bash 的 /tmp 与 Windows python 看到的 /tmp 不是同一个目录
#    ⇒ python 打开的是另一个文件（或打不开）⇒ 判据必挂（v0.241.0 实测踩到）。
BADOUT=$(curl -s -m 10 -X PUT -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"values":{"tpms_min_bar":9}}' -w '|%{http_code}' "$B/api/v1/thresholds")
BR="${BADOUT##*|}"
BADBODY="${BADOUT%|*}"
if [ "$BR" = "400" ]; then
  echo "$BADBODY" | python -c "
import json,sys
body=sys.stdin.read()
assert '胎压正常下限' in body, '拒收文案里没有中文名: %r' % body[:200]
assert 'tpms_min_bar' not in body, '拒收文案里出现了英文键名（车主看不懂）: %r' % body[:200]
" 2>/dev/null \
    && ok "thresholds 越界被拒（400 ＋ 中文名、不出现键名）" || fail "thresholds 越界拒收文案"
else
  fail "thresholds 越界应被拒（实际 $BR）"
fi
TH2=$(curl -s -m 10 -H "Authorization: Bearer $TOKEN" "$B/api/v1/thresholds")
echo "$TH2" | python -c "
import json,sys
d=json.load(sys.stdin)
by={i['key']: i['value'] for i in d['items']}
assert by['tpms_min_bar'] <= 3.5, '越界值居然落库了: %r' % by['tpms_min_bar']
" 2>/dev/null \
  && ok "thresholds 被拒的写入没有落库" || fail "thresholds 被拒的写入留下了脏数据"

# 19. **MCP 契约自检必须全绿**（v0.163.0）
#
# ⚠️ 为什么加这条：契约自检（mcp/check_tool_fields.py）本来**没人跑** ——
#   Hermes 闸门 10 只查「每个 check_* 函数有没有被调用」（**源码级**）
#   ⇒ 自检**红了也没人知道**。实测 2026-11-15：它已经红了 2 项（假红），
#   而闸门全绿 ⇒ 「MCP 字段自检 0 项不合规」这句话**本身可能是假绿**。
#
# ⇒ 现在它进冒烟：**每轮真跑一次，退出码非 0 就是冒烟失败**（禁止发版）。
CTF=$(python mcp/check_tool_fields.py 2>&1); CTF_RC=$?
if [ "$CTF_RC" -eq 0 ]; then
  ok "MCP 契约自检全绿（mcp/check_tool_fields.py）"
else
  fail "MCP 契约自检有不合规项（mcp/check_tool_fields.py）"
  echo "$CTF" | grep -E "✗|不合规" | head -10
fi

# 20. 「正在充电」必须与**最近一场会话**自洽（v0.208.0）
#
# ⚠️ 为什么加这条：TeslaMate 偶尔留下**没闭合**的会话（本机实测 2026-11-17 留了 5 条）
#    ⇒ 旧判据一直说「正在充电」⇒ App 显示充电绿、飞书「充电完成」提醒 13 天没响过，
#    而车端明明说「未插枪」⇒ **同一件事两个说法**。
# ⇒ 可观测形式：**active_charge 若存在，它必须就是最近一场会话**（/charges 的第一条）。
SA_ST=$(curl -s -m 15 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/status")
SA_CH=$(curl -s -m 15 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/charges?limit=1")
# ⚠️ **v0.218.0 订正**：判据挪到 scripts/check_active_charge.py ——
#   ① 判据本身订正：原来比的是「active_charge == /charges 第一条」
#      ⇒ 而 /charges **只列已闭合的会话** ⇒ 车**正在充电**时必然红
#      （实测 2026-12-06 12:35：active=107（进行中），/charges 第一条=106（11-30 那场））
#      ⇒ 改成「active_charge 必须是**最新那一场**」（开始时刻晚于最近一场已闭合会话的结束时刻）。
#   ② 抽成独立文件：判据要**能被负向探针直接咬**（AGENTS.md 的规矩）
#      ⇒ 内联在这儿的话，探针只能复制一份逻辑来测（测的不是真家伙）。
SA_OUT=$(SA_ST="$SA_ST" SA_CH="$SA_CH" python scripts/check_active_charge.py 2>&1)
if [ $? -eq 0 ]; then
  ok "「正在充电」与最近一场会话自洽（残留会话不算在充）"
else
  fail "「正在充电」与最近一场会话不自洽（残留会话冒充在充）"
  echo "$SA_OUT" | tail -1 | sed 's/^/    /'
fi

# 21. v0.219.0：地名兜底必须与缓存**逐字一致**（双向）
#
# ⚠️ 为什么加这条：兜底地名的链路是「后台按坐标算键 → 落库 → 接口按坐标算键去 JOIN」，
#    两处各写一遍坐标表达式 ⇒ 一旦不一致（少一位小数 / 只改了一边），
#    兜底会**静默失效**：接口返回空地名，而缓存里明明有地名。
#    ⇒ 编译、单测、静态闸门**全都发现不了** ⇒ 只有对着数据比才发现得了。
# ⚠️ 判据在 scripts/check_place_fallback.py（独立文件 ⇒ 负向探针能直接咬）。
SA_DRIVES=$(curl -s -m 20 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/drives?limit=20")
SA_CHARGES=$(curl -s -m 20 -H "Authorization: Bearer $TOKEN" "$B/api/v1/cars/1/charges?limit=20")
SA_PLACE_DB=$(docker exec -i teslamate-database-1 psql -U "$PU" -d "$PD" -A -t -F '|' -c "SELECT 'D' || d.id::text || '|' || COALESCE(pc.place_text, '') FROM drives d JOIN positions sp ON sp.id = d.start_position_id LEFT JOIN tm_place_cache pc ON pc.car_id = d.car_id AND pc.lat = round(sp.latitude::numeric, 5) AND pc.lng = round(sp.longitude::numeric, 5) WHERE d.car_id = 1 AND d.distance >= 0.1 AND d.start_address_id IS NULL AND d.start_geofence_id IS NULL UNION ALL SELECT 'C' || cp.id::text || '|' || COALESCE(pc2.place_text, '') FROM charging_processes cp JOIN positions sp2 ON sp2.id = cp.position_id LEFT JOIN tm_place_cache pc2 ON pc2.car_id = cp.car_id AND pc2.lat = round(sp2.latitude::numeric, 5) AND pc2.lng = round(sp2.longitude::numeric, 5) WHERE cp.car_id = 1 AND cp.charge_energy_added > 0.01 AND cp.address_id IS NULL AND cp.geofence_id IS NULL" 2>&1)
SA_OUT=$(SA_DRIVES="$SA_DRIVES" SA_CHARGES="$SA_CHARGES" SA_PLACE_DB="$SA_PLACE_DB" python scripts/check_place_fallback.py 2>&1)
if [ $? -eq 0 ]; then
  ok "地名兜底与缓存逐字一致（没有凭空的名字，也没有读不出来的地名）"
else
  fail "地名兜底与缓存不一致（兜底可能已静默失效）"
  echo "$SA_OUT" | tail -3 | sed 's/^/    /'
fi
echo "══ 结果：$PASS 过 / $FAIL 败 ══"
[ "$FAIL" -eq 0 ] && echo "✅ 冒烟通过" || echo "❌ 有失败项，禁止发版"
exit "$FAIL"
