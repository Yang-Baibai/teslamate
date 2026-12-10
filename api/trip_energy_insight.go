package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------- 「这一趟为什么费电」（v0.228.0） ----------
//
// ## 为什么要有它
//
// 车主看到「这一趟 178 Wh/km」只会问一句：**为什么**。
// 而现在的 App 只给**数**（能耗、爬升、温度都在详情页散着），
// **没有一句话回答「这趟为什么比平时费电」** ⇒ 商业 App（Tessie / TeslaFi）也基本只到「数」这一层。
//
// ⇒ 这一层用**本车自己的标定模型**做：
//
//	· **基线** = 本车**同速度档**历史趟次的标定法 Wh/km 中位数（**排除这一趟本身**）；
//	· **差值** = 这一趟比基线高/低多少（%）；
//	· **爬升归因** = 标定系数 × 与该档**典型坡度**之差（**同一套** climb_calib.go 系数）；
//	· **事实** = 平均车速 / 爬升 / 车外温度 / 空调开启时长（**只给事实，不编度数归因**）。
//
// ## ⚠️ 为什么不给「空调耗了 X 度」
//
// 本机 `positions.is_climate_on` **只在空调运行时才有值**（实测：每 15 秒一个采样点，
// 非空比例 323/16981）⇒ 空调的**功率**没有实测值 ⇒ 任何「空调耗了 N 度」都是**编的**。
// ⇒ 这里只给**开启时长占比**（事实）＋ 把其余差额归到「模型解释不了的部分」。
//
// ## 口径只有一处
//
// · Wh/km = **标定法净值**（(Δ标定续航) × efficiency × 1000 / km）—— 与 sqlClimbCalib **同一套公式**；
// · 速度分档 = 与 /consumption_model **同一套** [consumptionBucketEdges]；
// · 坡度系数 = 与爬升修正**同一套**（api/climb_calib.go，Basis 必须等于 calib_net）。

// ── ⓘ 里的口径说明（**每行 ≤ noteLineWidthLimit = 96**，不是常驻的 44）────────
//
// ⚠️ **为什么不住在 api/app_copy.go**：那儿是**常驻**文案（≤ 44）的定义处
//
//	（Hermes 闸门 26 扫它的每一条中文）⇒ ⓘ 的长句放进去会被判超宽。
//	⇒ ⓘ 的模板住在**本模块**，宽度由 api/app_copy_test.go 的单测钉住。
const (
	appCopyTripEnergyNoteBaseTmpl  = "基线 = 本车同速度档（%s）近 %d 趟的标定法 Wh/km 中位数（已排除这一趟）"
	appCopyTripEnergyNoteClimbTmpl = "爬升影响 = 标定系数 %s Wh/米 × 与该档典型坡度之差%s"
	appCopyTripEnergyNoteCITmpl    = "（95%% 区间 %s~%s）"
	appCopyTripEnergyNoteShortTmpl = "短途的每趟固定开销摊在几公里上 ⇒ 短途每公里本来就比长途高，不做对比"
)

const (
	// tripInsightMinVerdictSamples **下结论**（「这趟偏费电」）至少要这么多同档样本。
	// 比 /consumption_model 的建桶门槛（2 趟）更严：建桶是给参考数，下结论是给判断。
	tripInsightMinVerdictSamples = 5
	// tripInsightMinClimbWhPerKm 爬升那半句的门槛（能量影响 ≥ 1 Wh/km 才值得说）。
	tripInsightMinClimbWhPerKm = 1.0
)

// tripInsightDriveRow 这一趟的事实（DB）。
type tripInsightDriveRow struct {
	DriveID        int
	DistanceKm     float64
	DurationMin    int
	AscentM        int
	DescentM       int
	OutsideTempAvg *float64
	InsideTempAvg  *float64
	StartRated     *float64
	EndRated       *float64
	Efficiency     float64
}

// TripEnergyInsight 「这一趟为什么费电」的结论（服务端唯一一份，ADR #41）。
type TripEnergyInsight struct {
	// DriveID 这一趟。
	DriveID int `json:"drive_id"`
	// ── 事实 ──
	DistanceKm     *float64 `json:"distance_km"`
	DurationMin    *int     `json:"duration_min"`
	AvgSpeedKph    *int     `json:"avg_speed_kph"`
	WhPerKm        *float64 `json:"wh_per_km"`
	KwhUsed        *float64 `json:"kwh_used"`
	AscentM        *int     `json:"ascent_m"`
	DescentM       *int     `json:"descent_m"`
	OutsideTempAvg *float64 `json:"outside_temp_avg"`
	InsideTempAvg  *float64 `json:"inside_temp_avg"`
	// ClimateOnMinutes 空调**开启时长**（分钟，按采样跨度估）；nil = 没采到空调状态。
	ClimateOnMinutes *int `json:"climate_on_minutes"`
	// ClimateOnPct 空调开启时长占本趟的比例（%）。
	ClimateOnPct *int `json:"climate_on_pct"`
	// ── 基线（同速度档）──
	BaselineWhPerKm *float64 `json:"baseline_wh_per_km"`
	BaselineSamples int      `json:"baseline_samples"`
	BaselineLabel   string   `json:"baseline_label"`
	BaselineMinKph  int      `json:"baseline_min_kph"`
	BaselineMaxKph  int      `json:"baseline_max_kph"`
	// DeltaPct 这一趟比基线高/低多少（%，正 = 更费电）。
	DeltaPct *float64 `json:"delta_pct"`
	// ── 归因（标定法）──
	GradeUpMPerKm        *float64  `json:"grade_up_m_per_km"`
	GradeUpTypMPerKm     *float64  `json:"grade_up_typ_m_per_km"`
	GradeDownMPerKm      *float64  `json:"grade_down_m_per_km"`
	GradeDownTypMPerKm   *float64  `json:"grade_down_typ_m_per_km"`
	GradeUpDeltaMPerKm   *float64  `json:"grade_up_delta_m_per_km"`
	GradeDownDeltaMPerKm *float64  `json:"grade_down_delta_m_per_km"`
	ClimbExtraWhPerKm    *float64  `json:"climb_extra_wh_per_km"`
	ClimbExtraMeters     *float64  `json:"climb_extra_meters"`
	CUpCalibNet          *float64  `json:"c_up_calib_net_wh_per_m"`
	CRegenCalibNet       *float64  `json:"c_regen_calib_net_wh_per_m"`
	CUpCalibNetCI95      []float64 `json:"c_up_calib_net_ci95"`
	ModelNCalib          int       `json:"model_n_calib"`
	ModelR2Calib         *float64  `json:"model_r2_calib"`
	// ── 文案（服务端渲染，客户端只透传）──
	// Verdict 结论句（**常驻** ⇒ 宽度受 appCopyWidthLimit = 44 约束）。
	Verdict string `json:"verdict"`
	// EffectLine 归因那一句（**常驻** ⇒ 同样 ≤ 44）。
	EffectLine string `json:"effect_line"`
	// Note 口径说明（ⓘ 里逐行印 ⇒ 每行 ≤ noteLineWidthLimit = 96）。
	Note string `json:"note"`
	// Caveat 算不出来时**明说**（不给数，不编）。
	Caveat string `json:"caveat"`
}

// sqlTripInsightDrive 这一趟的事实。
const sqlTripInsightDrive = `
SELECT d.id,
       d.distance::float8,
       COALESCE(d.duration_min, 0),
       COALESCE(d.ascent, 0),
       COALESCE(d.descent, 0),
       d.outside_temp_avg::float8,
       d.inside_temp_avg::float8,
       d.start_rated_range_km::float8,
       d.end_rated_range_km::float8,
       c.efficiency::float8
FROM drives d
JOIN cars c ON c.id = d.car_id
WHERE d.id = $1 AND d.car_id = $2`

// sqlTripInsightClimate 空调采样（**只在空调运行时才有值**）。
const sqlTripInsightClimate = `
SELECT count(*), min(date), max(date)
FROM positions
WHERE drive_id = $1 AND car_id = $2 AND is_climate_on IS NOT NULL`

// tripInsightWhPerKm 标定法净值的 Wh/km（与 sqlClimbCalib **同一套公式**）。
//
// ⚠️ 标定续航**不降反升**的行程（受温度 / 胎压 / 充电后重算影响）⇒ 算出来是负数
//
//	⇒ 直接判「算不出来」（不给数，不编）。
func tripInsightWhPerKm(km float64, startRated, endRated *float64, efficiency float64) (float64, bool) {
	if km <= 0.1 || startRated == nil || endRated == nil || efficiency <= 0 {
		return 0, false
	}
	delta := *startRated - *endRated
	if delta <= 0 {
		return 0, false
	}
	w := delta * efficiency * 1000.0 / km
	if w < consumptionMinWh || w > consumptionMaxWh {
		return 0, false
	}
	return w, true
}

// tripInsightBaseline 同速度档的实测基线（**排除这一趟本身**）。
type tripInsightBaseline struct {
	WhPerKm float64
	Samples int
	MinKph  int
	MaxKph  int
}

// tripInsightBucketRange 给定速度落在哪一档（与 /consumption_model **同一套**边界）。
func tripInsightBucketRange(speedKph float64) (int, int, bool) {
	for i := 0; i < len(consumptionBucketEdges)-1; i++ {
		lo := consumptionBucketEdges[i]
		hi := consumptionBucketEdges[i+1]
		if hi == 0 {
			if speedKph >= float64(lo) {
				return lo, consumptionMaxKph, true
			}
			continue
		}
		if speedKph >= float64(lo) && speedKph < float64(hi) {
			return lo, hi, true
		}
	}
	return 0, 0, false
}

// tripInsightBaselineFor 取同速度档的基线（**排除这一趟**）。
//
// ⚠️ 样本少于 [consumptionMinBucketSamples] ⇒ **不给基线**（中位数不可信 ⇒ 不编）。
func tripInsightBaselineFor(rows []climbCalibRow, excludeDriveID int, speedKph float64) (tripInsightBaseline, bool) {
	lo, hi, ok := tripInsightBucketRange(speedKph)
	if !ok {
		return tripInsightBaseline{}, false
	}
	vals := make([]float64, 0, len(rows))
	for _, r := range rows {
		if r.driveID == excludeDriveID {
			continue
		}
		sp := float64(r.avgSpeedKph)
		if sp < float64(lo) || (hi != consumptionMaxKph && sp >= float64(hi)) {
			continue
		}
		if hi == consumptionMaxKph && sp < float64(lo) {
			continue
		}
		vals = append(vals, r.whPerKm)
	}
	if len(vals) < consumptionMinBucketSamples {
		return tripInsightBaseline{}, false
	}
	return tripInsightBaseline{
		WhPerKm: medianOfFloats(vals),
		Samples: len(vals),
		MinKph:  lo,
		MaxKph:  hi,
	}, true
}

// tripInsightClimb 爬升归因（**标定法口径**：系数 × 与该档典型坡度之差）。
//
// @param extraMeters 折算成「这一趟比该档典型多爬/少爬多少米」（更直观）。
func tripInsightClimb(model *ClimbModel, minKph, maxKph int, gradeUp, gradeDown, km float64) (
	typUp, typDown, deltaUp, deltaDown, extraWhPerKm, extraMeters float64, ok bool) {
	if model == nil || model.Basis != "calib_net" {
		return 0, 0, 0, 0, 0, 0, false
	}
	var typ *TypicalGrade
	for i := range model.TypicalGrade {
		t := model.TypicalGrade[i]
		// ⚠️ 末档在模型里是 MaxKph=0（开区间），而基线那边是 consumptionMaxKph
		//   ⇒ 两边**要归一化**再比，否则末档永远匹配不上（130 km/h 以上那档）。
		tMax := t.MaxKph
		if tMax == 0 {
			tMax = consumptionMaxKph
		}
		if t.MinKph == minKph && tMax == maxKph {
			typ = &t
			break
		}
	}
	if typ == nil {
		return 0, 0, 0, 0, 0, 0, false
	}
	typUp = typ.GradeUpTyp
	typDown = typ.GradeDownTyp
	deltaUp = gradeUp - typUp
	deltaDown = gradeDown - typDown
	// ⚠️ 公式与 climb_calib.go 的 delta 修正**同款**（相对该档典型坡度）。
	extraWhPerKm = model.CUpCalibNet*deltaUp - model.CRegenCalibNet*deltaDown
	if km > 0 {
		extraMeters = deltaUp * km
	}
	return typUp, typDown, deltaUp, deltaDown, extraWhPerKm, extraMeters, true
}

// tripInsightVerdict 结论句（**服务端渲染**，宽度受 app_copy.go 约束）。
//
// ⚠️ **v0.231.0 实测修正**：爬升那半句是**因**（解释这趟为什么偏费/偏省），
//
//	⇒ 只有当**爬升偏差与能量偏差同向**时才说它（费电 + 多爬 / 省电 + 少爬）；
//	否则**不说**（归因句 [tripInsightEffectLine] 仍给出爬升的净效果）。
//
// ⚠️ **原来按「能量差的符号」选词** ⇒ 明明**少爬**也说「多爬约 N 米」
//
//	（实测：期内少爬 408 米，结论句印成「多爬约 408 米」，
//	与同一张卡里的归因句「下坡回充多约 4.6 度」自相矛盾 ⇒ 假事实）。
func tripInsightVerdict(deltaPct float64, hasClimb bool, extraMeters float64) string {
	pct := int(math.Round(math.Abs(deltaPct)))
	high := deltaPct >= 0
	climbMeters := int(math.Round(math.Abs(extraMeters)))
	climbExplains := hasClimb && ((high && extraMeters > 0) || (!high && extraMeters < 0))
	switch {
	case pct < 3:
		return fmt.Sprintf(appCopyTripEnergyEvenTmpl, pct)
	case high && climbExplains:
		return fmt.Sprintf(appCopyTripEnergyHighClimbTmpl, pct, climbMeters)
	case high:
		return fmt.Sprintf(appCopyTripEnergyHighTmpl, pct)
	case climbExplains:
		return fmt.Sprintf(appCopyTripEnergyLowClimbTmpl, pct, climbMeters)
	default:
		return fmt.Sprintf(appCopyTripEnergyLowTmpl, pct)
	}
}

// tripInsightEffectLine 归因那一句（服务端渲染）。
func tripInsightEffectLine(extraWhPerKm float64, km float64) string {
	if km <= 0 {
		return ""
	}
	kwh := extraWhPerKm * km / 1000.0
	if math.Abs(kwh) < 0.05 {
		return ""
	}
	if kwh > 0 {
		return fmt.Sprintf(appCopyTripEnergyClimbUpTmpl, kwh)
	}
	return fmt.Sprintf(appCopyTripEnergyClimbDownTmpl, -kwh)
}

// tripInsightNote 口径说明（ⓘ 里逐行印 ⇒ 每行 ≤ 96）。
func tripInsightNote(label string, samples int, cUp float64, ci []float64) string {
	line1 := fmt.Sprintf(appCopyTripEnergyNoteBaseTmpl, label, samples)
	ciText := ""
	if len(ci) == 2 {
		ciText = fmt.Sprintf(appCopyTripEnergyNoteCITmpl, formatFloat3(ci[0]), formatFloat3(ci[1]))
	}
	line2 := fmt.Sprintf(appCopyTripEnergyNoteClimbTmpl, formatFloat3(cUp), ciText)
	return line1 + "\n" + line2
}

// handleTripEnergyInsight 「这一趟为什么费电」。
//
// GET /api/v1/cars/{car_id}/drives/{drive_id}/energy_insight
func handleTripEnergyInsight(w http.ResponseWriter, r *http.Request) {
	carID, err := strconv.Atoi(r.PathValue("car_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "car id 无效")
		return
	}
	driveID, err := strconv.Atoi(r.PathValue("drive_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "drive id 无效")
		return
	}
	ctx := context.Background()
	var row tripInsightDriveRow
	err = db.QueryRow(ctx, sqlTripInsightDrive, driveID, carID).Scan(
		&row.DriveID, &row.DistanceKm, &row.DurationMin, &row.AscentM, &row.DescentM,
		&row.OutsideTempAvg, &row.InsideTempAvg, &row.StartRated, &row.EndRated, &row.Efficiency)
	if err != nil {
		if err.Error() == "no rows in result set" {
			writeErr(w, http.StatusNotFound, "没有这一趟行程")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	out := &TripEnergyInsight{DriveID: row.DriveID}
	dist := row.DistanceKm
	out.DistanceKm = &dist
	dur := row.DurationMin
	out.DurationMin = &dur
	asc := row.AscentM
	out.AscentM = &asc
	desc := row.DescentM
	out.DescentM = &desc
	out.OutsideTempAvg = row.OutsideTempAvg
	out.InsideTempAvg = row.InsideTempAvg

	// 平均车速（与 sqlClimbCalib 同一套算法）。
	avgSpeed := 0
	if row.DistanceKm > 0 && row.DurationMin > 0 {
		avgSpeed = int(math.Round(row.DistanceKm / float64(row.DurationMin) * 60))
	}
	out.AvgSpeedKph = &avgSpeed

	// 实测 Wh/km 与用掉的度。
	if w2, ok := tripInsightWhPerKm(row.DistanceKm, row.StartRated, row.EndRated, row.Efficiency); ok {
		out.WhPerKm = &w2
		kwh := w2 * row.DistanceKm / 1000.0
		out.KwhUsed = &kwh
	} else {
		out.Caveat = appCopyTripEnergyCaveatNoWh
	}

	// 空调开启时长（**按采样跨度估** —— 本机只在空调运行时才有采样点）。
	var cCount int
	var cFirst, cLast *time.Time
	if err := db.QueryRow(ctx, sqlTripInsightClimate, driveID, carID).Scan(&cCount, &cFirst, &cLast); err == nil {
		if cCount > 0 && cFirst != nil && cLast != nil {
			mins := int(math.Round(cLast.Sub(*cFirst).Minutes()))
			if mins < 0 {
				mins = 0
			}
			out.ClimateOnMinutes = &mins
			if row.DurationMin > 0 {
				pct := int(math.Round(float64(mins) / float64(row.DurationMin) * 100))
				if pct > 100 {
					pct = 100
				}
				out.ClimateOnPct = &pct
			}
		}
	}

	// 基线 ＋ 归因（**要本车的历史** ⇒ 样本不够就明说，不给数）。
	rows, err := loadClimbCalibRows(ctx, carID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	model, modelErr := computeClimbCalib(carID)

	// ⚠️ **短途不给基线**（v0.228.0 实测踩到）：基线样本全是**20 公里以上**的趟
	//   ⇒ 把 4 公里的市区短途跟它们比 ⇒ 会得出「偏费电 72%」这种**误导**结论
	//   （每趟的固定开销摊在几公里上 ⇒ 短途每公里本来就高）。
	// ⇒ 短途只给事实，并**明说**为什么没有基线。
	tooShort := row.DistanceKm < consumptionMinKm
	if tooShort {
		out.Caveat = appCopyTripEnergyCaveatShortTrip
		out.Note = appCopyTripEnergyNoteShortTmpl
	}
	if !tooShort && len(rows) > 0 && avgSpeed > 0 {
		if base, ok := tripInsightBaselineFor(rows, row.DriveID, float64(avgSpeed)); ok {
			b := base.WhPerKm
			out.BaselineWhPerKm = &b
			out.BaselineSamples = base.Samples
			out.BaselineMinKph = base.MinKph
			out.BaselineMaxKph = base.MaxKph
			out.BaselineLabel = tripInsightBucketLabel(base.MinKph, base.MaxKph)
			if out.WhPerKm != nil {
				delta := (*out.WhPerKm/base.WhPerKm - 1.0) * 100.0
				out.DeltaPct = &delta
			}
			// ⚠️ 样本太少 ⇒ **不下结论**（中位数本身不可信 ⇒ 不能说「偏费电」）。
			//   门槛比 /consumption_model 的建桶门槛（2 趟）**更严**：
			//   建桶是「给个参考数」，下结论是「给一句判断」⇒ 后者要求更多样本。
			if base.Samples < tripInsightMinVerdictSamples {
				out.Caveat = appCopyTripEnergyCaveatFewSamples
				out.DeltaPct = nil
			}
		} else {
			out.Caveat = appCopyTripEnergyCaveatNoBaseline
		}
	}

	if modelErr == nil {
		out.ModelNCalib = model.NCalib
		r2 := model.R2Calib
		out.ModelR2Calib = &r2
		cUp := model.CUpCalibNet
		out.CUpCalibNet = &cUp
		cRegen := model.CRegenCalibNet
		out.CRegenCalibNet = &cRegen
		out.CUpCalibNetCI95 = model.CUpCalibNetCI95
		if row.DistanceKm > 0 {
			gUp := float64(row.AscentM) / row.DistanceKm
			gDn := float64(row.DescentM) / row.DistanceKm
			gu := gUp
			gd := gDn
			out.GradeUpMPerKm = &gu
			out.GradeDownMPerKm = &gd
			if out.BaselineSamples > 0 {
				tUp, tDown, dUp, dDown, extra, extraM, ok := tripInsightClimb(&model, out.BaselineMinKph, out.BaselineMaxKph, gUp, gDn, row.DistanceKm)
				if ok {
					out.GradeUpTypMPerKm = &tUp
					out.GradeDownTypMPerKm = &tDown
					out.GradeUpDeltaMPerKm = &dUp
					out.GradeDownDeltaMPerKm = &dDown
					e := extra
					out.ClimbExtraWhPerKm = &e
					em := extraM
					out.ClimbExtraMeters = &em
				}
			}
		}
	}

	// 结论句 ＋ 归因句 ＋ 口径说明（**都在服务端渲染**）。
	if out.DeltaPct != nil {
		// ⚠️ 爬升那半句只在**能量影响够大**时才说（|ΔWh/km| ≥ 1）
		//   —— 实测：这一趟只比该档典型少爬 8 米（能量差 0.29 Wh/km）⇒ 那半句没意义。
		hasClimb := out.ClimbExtraWhPerKm != nil && math.Abs(*out.ClimbExtraWhPerKm) >= tripInsightMinClimbWhPerKm
		out.Verdict = tripInsightVerdict(*out.DeltaPct, hasClimb, derefOr(out.ClimbExtraMeters, 0))
	}
	if out.ClimbExtraWhPerKm != nil {
		out.EffectLine = tripInsightEffectLine(*out.ClimbExtraWhPerKm, row.DistanceKm)
	}
	if out.BaselineSamples > 0 && out.CUpCalibNet != nil {
		out.Note = tripInsightNote(out.BaselineLabel, out.BaselineSamples, *out.CUpCalibNet, out.CUpCalibNetCI95)
	}

	writeJSON(w, out)
}

// formatFloat3 保留三位小数（去掉多余的 0）。
func formatFloat3(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", v), "0"), ".")
}

// tripInsightBucketLabel 基线那一档的中文标签（例：「60~90 km/h」）。
func tripInsightBucketLabel(minKph, maxKph int) string {
	if maxKph >= consumptionMaxKph {
		return fmt.Sprintf("%d km/h 以上", minKph)
	}
	return fmt.Sprintf("%d~%d km/h", minKph, maxKph)
}

// derefOr 取指针值（nil ⇒ 0）。
func derefOr(p *float64, def float64) float64 {
	if p == nil {
		return def
	}
	return *p
}

// loadClimbCalibRows 取标定法口径的每趟样本（**同一份 SQL**，不另写一套）。
func loadClimbCalibRows(ctx context.Context, carID int) ([]climbCalibRow, error) {
	rows, err := db.Query(ctx, sqlClimbCalib, carID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []climbCalibRow{}
	for rows.Next() {
		var r climbCalibRow
		if err := rows.Scan(&r.driveID, &r.startDate, &r.km, &r.minutes, &r.ascentM, &r.descentM, &r.avgSpeedKph, &r.whPerKm); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
