package console

import (
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkGeneration 单独测量初次发布及仅变更业务配置时的换代，排除建库、写配置与最终停机。
func BenchmarkGeneration(b *testing.B) {
	for _, mode := range []string{"start", "reload"} {
		b.Run(mode, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				dir := b.TempDir()
				path := filepath.Join(dir, "config.yaml")
				db := filepath.Join(dir, "console.db")
				writeConfig := func(titleMax int) {
					config := generationConfig(dir, titleMax, 1<<20, db)
					// 保持正常日志接线，同时避免输出覆盖标准 benchmark 结果行。
					writeGenerationConfig(b, path, strings.Replace(config, "level: info", "level: error", 1))
				}
				writeConfig(120)
				owner, _ := newGenerationTestCoordinator(b, path)
				if mode == "start" {
					b.StartTimer()
				}
				if err := owner.Start(b.Context()); err != nil {
					b.Fatal(err)
				}
				if mode == "reload" {
					writeConfig(121)
					b.StartTimer()
					if _, err := owner.Reload(b.Context()); err != nil {
						b.Fatal(err)
					}
				}
				b.StopTimer()
				stats := owner.Diagnostics()
				b.ReportMetric(float64(len(stats.ResourceBuilt)), "built/op")
				b.ReportMetric(float64(len(stats.ResourceReused)), "reused/op")
				if err := owner.Stop(b.Context()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
