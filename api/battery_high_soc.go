package main

import (
	"context"
	"fmt"
	"time"
)

// ── 电池深度分析 v1.1：高电量静置（阶段 2 非遥测补齐）────────────────────
//
// 口径与取舍见 docs/39（Gemini 双身份建议 + 本机核实）：
//   · 只用既有 TeslaMate 表（charging_processes / drives），不依赖未验真新遥测；
//   · 只看事实：充到高电量后停了多久、几次，不判断伤不伤电池、不给充电建议；
//   · 不预设电芯体系（LFP / 三元对高 SOC 静置敏感度不同，实车材料未提供电芯类型）；
//   · 停放时长 = 充电结束 → 下一次行驶或下一次充电开始（取更早者）；
//   · 仍在停放（之后还没有任何行驶/充电记录）的场次单独报，不混入已闭环统计。

const (
	// 高电量门槛：充电结束时的车机电量读数（%）。
	analysisHighSocMinSoc = 90
	// 停放时长分档（小时）。
	analysisHighSocHours12 = 12.0
	analysisHighSocHours24 = 24.0
	// 已闭环样本低于此值标 low_confidence。
	analysisHighSocMinSamples = 5
	// 温度上下文：充电期间平均气温 ≥25°C 单列计数（环境气温，非电芯温度）。
	analysisHighSocHotTemp = 25.0
)

// analysisStage1BatteryFields 阶段 1（docs/34）新增的 16 个电池遥测字段。
//
// ⚠️ telemetry_pending.fields_with_sample 只统计这 16 个字段里有样本的个数
// （旧 35 个字段不算「新遥测」—— 2026-12-28 修正：此前数的是全表 49 个）。
var analysisStage1BatteryFields = []string{
	"PackVoltage", "PackCurrent", "BMSState",
	"BrickVoltageMax", "BrickVoltageMin", "NumBrickVoltageMax", "NumBrickVoltageMin",
	"ModuleTempMax", "ModuleTempMin", "NumModuleTempMax", "NumModuleTempMin",
	"BatteryHeaterOn", "EnergyRemaining",
	"BmsFullchargecomplete", "LifetimeEnergyUsed", "LifetimeEnergyGainedRegen",
}

// analysisHighSocRow 一场高电量充电（充电结束电量 ≥90%）与它之后最近的「下一次用车/充电」。
type analysisHighSocRow struct {
	EndDate     time.Time
	EndSoc      int
	OutsideTemp *float64
	NextAt      *time.Time // 下一次行驶或下一次充电的开始时刻；nil = 之后还没有记录（仍在停放）
}

type analysisHighSocSummary struct {
	Qualifying      int
	FullCharge      int
	Closed          int
	Ongoing         int
	TotalHours      float64
	MaxHours        float64
	Over12h         int
	Over24h         int
	HotN            int
	TempKnown       int
	OngoingMaxHours float64
}

// summarizeHighSocDwell 汇总高电量静置事实（纯函数，可单测）。
func summarizeHighSocDwell(rows []analysisHighSocRow, now time.Time) analysisHighSocSummary {
	var s analysisHighSocSummary
	s.Qualifying = len(rows)
	for _, r := range rows {
		if r.EndSoc >= 100 {
			s.FullCharge++
		}
		if r.OutsideTemp != nil {
			s.TempKnown++
			if *r.OutsideTemp >= analysisHighSocHotTemp {
				s.HotN++
			}
		}
		if r.NextAt != nil {
			h := r.NextAt.Sub(r.EndDate).Hours()
			if h < 0 {
				h = 0
			}
			s.Closed++
			s.TotalHours += h
			if h > s.MaxHours {
				s.MaxHours = h
			}
			if h >= analysisHighSocHours12 {
				s.Over12h++
			}
			if h >= analysisHighSocHours24 {
				s.Over24h++
			}
			continue
		}
		s.Ongoing++
		h := now.Sub(r.EndDate).Hours()
		if h < 0 {
			h = 0
		}
		if h > s.OngoingMaxHours {
			s.OngoingMaxHours = h
		}
	}
	return s
}

func highSocCaveatLines() []string {
	return []string{
		"停放时长 = 充电结束到下一次行驶或下一次充电开始（取更早者）。",
		"不扣停放期间哨兵/待机耗电；只陈述事实，不判断对电池的影响。",
	}
}

func buildHighSocSection(rows []analysisHighSocRow, now time.Time) BatteryAnalysisSection {
	sec := BatteryAnalysisSection{Key: "high_soc_dwell", Title: "高电量静置", Details: []string{}}
	s := summarizeHighSocDwell(rows, now)
	if s.Qualifying == 0 {
		sec.Status = analysisStatusInsufficient
		sec.Summary = appCopyBatteryAnalysisHighSocNone
		sec.Details = append(sec.Details,
			"还没有充电结束电量 ≥90% 的已结束充电记录。",
			"「高电量静置」= 充到高电量后的停放时长，只看事实，不判断对电池的影响。")
		return sec
	}
	if s.Closed == 0 {
		sec.Status = analysisStatusInsufficient
		sec.Summary = appCopyBatteryAnalysisHighSocInsufficient
		sec.Meta = fmt.Sprintf("仍在停放 %d 场", s.Ongoing)
		sec.Details = append(sec.Details,
			fmt.Sprintf("充电结束电量 ≥90%% 的场次 %d 场；都还没等到下一次行驶或再次充电。", s.Qualifying),
			fmt.Sprintf("仍在停放 %d 场，最长已 %.0f 小时（截至统计时刻）。", s.Ongoing, s.OngoingMaxHours))
		sec.Details = append(sec.Details, highSocCaveatLines()...)
		return sec
	}
	if s.Closed < analysisHighSocMinSamples {
		sec.Status = analysisStatusLowConfidence
	} else {
		sec.Status = analysisStatusOK
	}
	sec.Summary = fmt.Sprintf(appCopyBatteryAnalysisHighSocTmpl, s.Over24h, s.Closed)
	sec.Meta = fmt.Sprintf("≥12 小时 %d 场 · 最长 %.0f 小时", s.Over12h, s.MaxHours)
	sec.Details = append(sec.Details,
		fmt.Sprintf("充电结束电量 ≥90%% 的场次 %d 场（其中 100%% 满充 %d 场）；已匹配后续用车的 %d 场，仍在停放 %d 场。",
			s.Qualifying, s.FullCharge, s.Closed, s.Ongoing),
		fmt.Sprintf("已闭环停放 ≥12 小时 %d 场、≥24 小时 %d 场；累计 %.0f 小时，最长 %.0f 小时。",
			s.Over12h, s.Over24h, s.TotalHours, s.MaxHours))
	if s.Ongoing > 0 {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"另有仍在停放 %d 场（最长已 %.0f 小时，截至统计时刻，不并入上面）。", s.Ongoing, s.OngoingMaxHours))
	}
	if s.TempKnown > 0 {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"充电期间平均气温 ≥25°C 的场次 %d 场（环境气温，非电芯温度；缺气温 %d 场）。", s.HotN, s.Qualifying-s.TempKnown))
	} else {
		sec.Details = append(sec.Details, "充电记录没有气温数据，未统计温度叠加。")
	}
	sec.Details = append(sec.Details, highSocCaveatLines()...)
	return sec
}

// sqlHighSocDwellRows 取高电量已结束充电，以及之后最近的行驶/充电开始时刻。
//
// ⚠️ LEAST 在 PostgreSQL 里忽略 NULL ⇒ 任一事件存在就取它；两者都无 ⇒ NULL（仍在停放）。
const sqlHighSocDwellRows = `
SELECT cp.end_date,
       cp.end_battery_level,
       cp.outside_temp_avg::float8,
       LEAST(
         (SELECT min(d.start_date) FROM drives d
           WHERE d.car_id = cp.car_id AND d.start_date >= cp.end_date),
         (SELECT min(c2.start_date) FROM charging_processes c2
           WHERE c2.car_id = cp.car_id AND c2.id <> cp.id AND c2.start_date >= cp.end_date)
       ) AS next_at
FROM charging_processes cp
WHERE cp.car_id = $1
  AND cp.end_date IS NOT NULL
  AND cp.end_battery_level >= 90
  AND COALESCE(cp.charge_energy_added, 0) > 0.01
ORDER BY cp.end_date`

func queryHighSocDwellRows(ctx context.Context, carID int) ([]analysisHighSocRow, error) {
	rows, err := db.Query(ctx, sqlHighSocDwellRows, carID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []analysisHighSocRow{}
	for rows.Next() {
		var r analysisHighSocRow
		if err := rows.Scan(&r.EndDate, &r.EndSoc, &r.OutsideTemp, &r.NextAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
