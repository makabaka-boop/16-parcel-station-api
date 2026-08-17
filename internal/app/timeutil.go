package app

import "time"

// SQLite 以 TEXT 存储/读取时间戳。统一使用 UTC 的 "2006-01-02 15:04:05" 格式：
//  1. SQLite 的 date()/datetime() 函数可原生解析该格式，便于统计与比较；
//  2. 读取时显式 parse 回 time.Time（UTC），避免依赖驱动隐式转换（modernc 返回 string）。
const tsLayout = "2006-01-02 15:04:05"

// dateLayout 仅日期部分的格式
const dateLayout = "2006-01-02"

// nowTS 返回当前 UTC 时间的字符串表示
func nowTS() string { return time.Now().UTC().Format(tsLayout) }

// todayDate 返回当前 UTC 日期（YYYY-MM-DD）
func todayDate() string { return time.Now().UTC().Format(dateLayout) }

// formatTS 将 time.Time 格式化为存储字符串
func formatTS(t time.Time) string {
	if t.IsZero() {
		return nowTS()
	}
	return t.UTC().Format(tsLayout)
}

// parseTS 将存储字符串解析为 UTC time.Time
func parseTS(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := time.ParseInLocation(tsLayout, s, time.UTC); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	return time.Time{}
}
