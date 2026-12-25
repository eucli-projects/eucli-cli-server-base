package localinst

import (
	"fmt"
	"sort"
	"time"
)

// BenchmarkOptions configures warmup + multi-round percentile benchmark verification.
type BenchmarkOptions struct {
	Name         string
	WarmupRounds int
	SampleRounds int
	MaxMedian    time.Duration
	MaxP95       time.Duration
}

// BenchmarkResult summarizes sampled timings and pass/fail threshold evaluation.
type BenchmarkResult struct {
	Name    string          `json:"name"`
	Samples []time.Duration `json:"samples"`
	Median  time.Duration   `json:"median"`
	P95     time.Duration   `json:"p95"`
	Passed  bool            `json:"passed"`
}

// RunBenchmark warms up fn, records SampleRounds timings, computes median/p95,
// and converts continuous timing metrics into a binary threshold verdict.
func RunBenchmark(opts BenchmarkOptions, fn func() error) (BenchmarkResult, error) {
	if opts.SampleRounds <= 0 {
		return BenchmarkResult{}, fmt.Errorf("基准采样轮次 SampleRounds 必须为正整数，收到 %d", opts.SampleRounds)
	}
	if opts.WarmupRounds < 0 {
		return BenchmarkResult{}, fmt.Errorf("预热轮次 WarmupRounds 不能为负，收到 %d", opts.WarmupRounds)
	}
	for i := 0; i < opts.WarmupRounds; i++ {
		if err := fn(); err != nil {
			return BenchmarkResult{}, fmt.Errorf("基准 %q 第 %d 轮预热失败: %w", opts.Name, i+1, err)
		}
	}

	samples := make([]time.Duration, 0, opts.SampleRounds)
	for i := 0; i < opts.SampleRounds; i++ {
		start := time.Now()
		if err := fn(); err != nil {
			return BenchmarkResult{}, fmt.Errorf("基准 %q 第 %d 轮采样失败: %w", opts.Name, i+1, err)
		}
		samples = append(samples, time.Since(start))
	}

	sorted := append([]time.Duration(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	median := sorted[len(sorted)/2]
	p95Idx := int(float64(len(sorted)-1) * 0.95)
	p95 := sorted[p95Idx]

	passed := (opts.MaxMedian <= 0 || median <= opts.MaxMedian) && (opts.MaxP95 <= 0 || p95 <= opts.MaxP95)
	return BenchmarkResult{
		Name:    opts.Name,
		Samples: samples,
		Median:  median,
		P95:     p95,
		Passed:  passed,
	}, nil
}
