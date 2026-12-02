package business

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync/atomic"
	"unicode"
)

const (
	MemoryEvolutionIntentDedupeDefault = true
	MemoryEvolutionIntentSignalLimit   = 12
)

var memoryEvolutionIntentDedupe atomic.Bool

func init() {
	memoryEvolutionIntentDedupe.Store(MemoryEvolutionIntentDedupeDefault)
}

type EvolutionIntent struct {
	Detected   bool     `json:"detected"`
	Signals    []string `json:"signals,omitempty"`
	Normalized string   `json:"normalized,omitempty"`
	DedupeKey  string   `json:"dedupeKey,omitempty"`
}

var memoryEvolutionStrongPhrases = []string{
	"希望你学会",
	"希望你能学会",
	"你要学会",
	"你应该学会",
	"希望你改进",
	"希望你能改进",
	"希望你下次",
	"下次别再",
	"下次不要再",
	"别再这样",
	"不要再这样",
	"记住这个教训",
	"记住这次教训",
	"吸取这次教训",
	"please learn",
	"you should learn",
	"try to learn",
	"learn from this",
	"learn from your mistake",
}

var memoryEvolutionLearningPhrases = []string{
	"学会",
	"学到",
	"吸取教训",
	"记住教训",
	"长记性",
	"别再犯",
	"不要再犯",
	"不要重复",
	"避免再犯",
	"避免重复",
	"改进",
	"改正",
	"纠正",
	"下次注意",
	"优化你的",
	"提升你的",
	"调整你的",
	"learn to",
	"learn from",
	"improve your",
	"improve how you",
	"avoid repeating",
	"dont repeat",
	"don't repeat",
	"do better next time",
}

var memoryEvolutionFramingPhrases = []string{
	"你",
	"你的",
	"下次",
	"以后",
	"下回",
	"今后",
	"自己",
	"you",
	"your",
	"next time",
	"going forward",
	"in future",
}

var memoryEvolutionFailurePhrases = []string{
	"又错",
	"总是错",
	"老是错",
	"重复犯错",
	"同样的错误",
	"犯同样的错",
	"又搞错",
	"又弄错",
	"还是错",
	"failed again",
	"same mistake",
	"wrong again",
}

var memoryEvolutionArtifactPhrases = []string{
	"代码",
	"函数",
	"脚本",
	"接口",
	"查询",
	"文章",
	"文档",
	"方案",
	"简历",
	"论文",
	"表格",
	"邮件",
	"报告",
	"文案",
	"这段",
	"这个文件",
	"code",
	"function",
	"script",
	"essay",
	"document",
	"resume",
	"spreadsheet",
	"email",
	"report",
}

func MemoryEvolutionIntentDedupeEnabled() bool {
	return memoryEvolutionIntentDedupe.Load()
}

func SetMemoryEvolutionIntentDedupe(enabled bool) {
	memoryEvolutionIntentDedupe.Store(enabled)
}

func ClassifyEvolutionIntent(text string) EvolutionIntent {
	folded := FoldEvolutionText(text)
	if folded == "" {
		return EvolutionIntent{}
	}
	strong := matchedEvolutionPhrases(folded, "strong", memoryEvolutionStrongPhrases)
	learning := matchedEvolutionPhrases(folded, "learning", memoryEvolutionLearningPhrases)
	framing := matchedEvolutionPhrases(folded, "framing", memoryEvolutionFramingPhrases)
	failure := matchedEvolutionPhrases(folded, "failure", memoryEvolutionFailurePhrases)
	artifact := matchedEvolutionPhrases(folded, "artifact", memoryEvolutionArtifactPhrases)
	signals := make([]string, 0, MemoryEvolutionIntentSignalLimit)
	for _, group := range [][]string{strong, learning, framing, failure, artifact} {
		signals = append(signals, group...)
	}
	if len(signals) > MemoryEvolutionIntentSignalLimit {
		signals = signals[:MemoryEvolutionIntentSignalLimit]
	}
	return EvolutionIntent{
		Detected:   len(strong) > 0 || len(learning) > 0 && len(artifact) == 0 && (len(framing) > 0 || len(failure) > 0),
		Signals:    signals,
		Normalized: NormalizeEvolutionText(text),
		DedupeKey:  EvolutionIntentDedupeKey(text),
	}
}

func matchedEvolutionPhrases(folded, group string, phrases []string) []string {
	matched := make([]string, 0, len(phrases))
	for _, phrase := range phrases {
		if strings.Contains(folded, phrase) {
			matched = append(matched, group+":"+phrase)
		}
	}
	return matched
}

func FoldEvolutionText(text string) string {
	var builder strings.Builder
	builder.Grow(len(text))
	for _, letter := range text {
		switch {
		case letter == '\u3000':
			builder.WriteRune(' ')
		case letter >= '\uFF01' && letter <= '\uFF5E':
			builder.WriteRune(unicode.ToLower(letter - 0xFEE0))
		case letter == '\u200B' || letter == '\u200C' || letter == '\u200D' || letter == '\uFEFF':
		default:
			builder.WriteRune(unicode.ToLower(letter))
		}
	}
	return strings.Join(strings.Fields(builder.String()), " ")
}

func NormalizeEvolutionText(text string) string {
	folded := FoldEvolutionText(text)
	var builder strings.Builder
	builder.Grow(len(folded))
	for _, letter := range folded {
		if unicode.IsPunct(letter) || unicode.IsSymbol(letter) {
			continue
		}
		builder.WriteRune(letter)
	}
	return strings.Join(strings.Fields(builder.String()), " ")
}

func EvolutionIntentDedupeKey(text string) string {
	normalized := NormalizeEvolutionText(text)
	if normalized == "" {
		return ""
	}
	digest := sha256.Sum256([]byte("memory-evolution-intent\x00" + normalized))
	return hex.EncodeToString(digest[:])[:32]
}
