package coordination

import (
	"fmt"
	"os"
	"time"
)

// W7BTiming 是 E01-01 指标 D 根因定位专用的临时计时开关，仅当
// AMITIA_W7B_TIMING 非空时输出到标准输出，定位完成后删除。
var W7BTiming = os.Getenv("AMITIA_W7B_TIMING") != ""

func W7BMark(stage string, start time.Time) {
	if !W7BTiming {
		return
	}
	fmt.Printf("[W7B-TIMING] %-30s %s\n", stage, time.Since(start).Round(time.Microsecond))
}
