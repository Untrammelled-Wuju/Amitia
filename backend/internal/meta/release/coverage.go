//go:build rsi_meta

package release

import (
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

type CoverageRow struct {
	ToolID        string
	Discoverable  bool
	Controllable  bool
	Substitutable bool
	Evolvable     bool
	Gap           string
}

type Summary struct {
	Total         int
	Discoverable  int
	Controllable  int
	Substitutable int
	Evolvable     int
	FullyCovered  int
	Gaps          int
}

func (s Summary) AllDimensionsProven() bool {
	if s.Total <= 0 {
		return false
	}
	if s.Discoverable != s.Total || s.Controllable != s.Total || s.Substitutable != s.Total || s.Evolvable != s.Total {
		return false
	}
	return s.FullyCovered == s.Total && s.Gaps == 0
}

func ValidateCoverageRows(rows []CoverageRow) error {
	seen := make(map[string]struct{}, len(rows))
	for index, row := range rows {
		id := strings.TrimSpace(row.ToolID)
		if id == "" {
			return fmt.Errorf("%w: 第 %d 行工具标识为空", meta.ErrMetaInput, index)
		}
		if _, ok := seen[id]; ok {
			return fmt.Errorf("%w: 工具 %s 在覆盖表中重复", meta.ErrMetaInput, id)
		}
		seen[id] = struct{}{}
	}
	return nil
}

func Summarize(rows []CoverageRow) Summary {
	summary := Summary{Total: len(rows)}
	for _, row := range rows {
		if row.Discoverable {
			summary.Discoverable++
		}
		if row.Controllable {
			summary.Controllable++
		}
		if row.Substitutable {
			summary.Substitutable++
		}
		if row.Evolvable {
			summary.Evolvable++
		}
		if row.Discoverable && row.Controllable && row.Substitutable && row.Evolvable {
			summary.FullyCovered++
		}
		if strings.TrimSpace(row.Gap) != "" {
			summary.Gaps++
		}
	}
	return summary
}

func DenyAdapterInflation(adapters int, summary Summary) error {
	if summary.Total <= 0 {
		return fmt.Errorf("%w: 覆盖统计没有任何工具，不能声明覆盖率", meta.ErrMetaInput)
	}
	if adapters < 0 {
		return fmt.Errorf("%w: adapter 数量为负 %d", meta.ErrMetaInput, adapters)
	}
	if adapters != summary.Total {
		return fmt.Errorf("%w: adapter 数量 %d 与工具总数 %d 不一致", meta.ErrMetaEvidence, adapters, summary.Total)
	}
	if summary.AllDimensionsProven() {
		return nil
	}
	return fmt.Errorf("%w: %d 个 adapter 不能替代四维逐项取证（可发现 %d/%d、可控 %d/%d、可替代 %d/%d、可进化 %d/%d、全维覆盖 %d、缺口 %d）",
		meta.ErrMetaEvidence, adapters,
		summary.Discoverable, summary.Total,
		summary.Controllable, summary.Total,
		summary.Substitutable, summary.Total,
		summary.Evolvable, summary.Total,
		summary.FullyCovered, summary.Gaps)
}
