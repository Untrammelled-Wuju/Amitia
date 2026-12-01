//go:build rsi_meta && rsi_bench

package evaluation

func NewHiddenSetFromCases(id string, cases []RevealedCase) (*HiddenSet, error) {
	hidden := make([]hiddenCase, 0, len(cases))
	for _, item := range cases {
		hidden = append(hidden, hiddenCase{
			caseID:   item.CaseID,
			evidence: append([]string(nil), item.Evidence...),
			labels:   append([]string(nil), item.Labels...),
		})
	}
	return NewHiddenSet(id, hidden)
}
