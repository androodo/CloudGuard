// Bench drives the real parser, engine and transaction store sequentially.
package main

import (
	"cloudguard/internal/core"
	"cloudguard/internal/demo"
	"cloudguard/internal/events"
	"cloudguard/internal/store"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"time"
)

type trial struct {
	Index    int
	Class    string
	Expected string
	raw      []byte
}
type record struct {
	Index             int
	Class, Expected   string
	LatencyUS         int64
	Attempts, Created int
	Duplicate, Dead   bool
	Reason            string
}
type summary struct {
	Store, OS, Arch, Go                                                                    string
	CPUs, Deliveries, Created, Duplicates, Retries, DeadLetters, Recovered, TP, TN, FP, FN int
	P50us, P95us, P99us                                                                    int64
	Seconds, Throughput, Precision, Recall                                                 float64
}
type fault struct {
	core.Inspector
	remaining int
}

func (i *fault) Inspect(ctx context.Context, a, r string) (core.Resource, int64, error) {
	if i.remaining > 0 {
		i.remaining--
		return core.Resource{}, 0, errors.New("injected inventory timeout")
	}
	return i.Inspector.Inspect(ctx, a, r)
}
func check(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	rounds := flag.Int("rounds", 20, "sets of 12")
	port := flag.Int("ddb", 18743, "local port; 0 for memory")
	flag.Parse()
	if *rounds < 1 || *rounds > 500 {
		panic("rounds must be 1-500")
	}
	ctx := context.Background()
	m := summary{Store: "Memory", OS: runtime.GOOS, Arch: runtime.GOARCH, Go: runtime.Version(), CPUs: runtime.NumCPU()}
	var s core.FindingStore = store.NewMemory()
	if *port != 0 {
		d, err := store.Local(ctx, *port, fmt.Sprintf("CloudGuardBench%d", time.Now().UnixNano()))
		check(err)
		s = d
		m.Store = "DynamoDB Local"
	}
	e := core.New(s)
	inject := &fault{Inspector: e.Inspector}
	e.Inspector = inject
	var trials []trial
	// Independent labels are fixed by fixture index, never inferred from the detector.
	codes := []string{"S3-01", "IAM-01", "NET-01", "LOG-01", "ENC-01", "TAG-01", "", "", "", "", "S3-01", ""}
	for round := 0; round < *rounds; round++ {
		rows := demo.Resources(demo.Main)
		for i, code := range codes {
			index := round*12 + i
			r := rows[i%7]
			class := "violation"
			if i == 6 {
				class = "clean"
			}
			if i == 7 {
				class = "clean"
				r = rows[2]
				r.Ingress[0].CIDR = "10.0.0.0/8"
			}
			if i == 10 || i == 11 {
				r = rows[0]
				class = "transient"
				if i == 11 {
					class = "permanent"
				}
			}
			r.ARN += fmt.Sprintf("-%04d", index)
			body := demo.Event(r, index+1)
			switch i {
			case 8:
				class = "duplicate"
				body = trials[round*12].raw
			case 9:
				class = "malformed"
				body = []byte("{")
			default:
				check(demo.Ensure(ctx, s, r))
			}
			trials = append(trials, trial{index, class, code, body})
		}
	}
	run := events.Handler(e)
	results := []record{}
	var samples []int64
	start := time.Now()
	for _, t := range trials {
		inject.remaining = 0
		if t.Class == "transient" {
			inject.remaining = 2
		}
		if t.Class == "permanent" {
			inject.remaining = 3
		}
		result := events.Deliver(ctx, run, demo.Main, t.raw, 2*time.Millisecond)
		us := result.Elapsed.Microseconds()
		samples = append(samples, us)
		results = append(results, record{t.Index, t.Class, t.Expected, us, result.Attempts, result.Created, result.Duplicate, result.Dead, result.Reason})
		m.Deliveries++
		m.Created += result.Created
		m.Retries += result.Attempts - 1
		if result.Duplicate {
			m.Duplicates++
		}
		if result.Dead {
			m.DeadLetters++
		}
		if t.Class == "transient" && result.Attempts == 3 && !result.Dead {
			m.Recovered++
		}
	}
	m.Seconds = time.Since(start).Seconds()
	m.Throughput = float64(len(trials)) / m.Seconds
	fs, err := e.Findings(ctx, demo.Main)
	check(err)
	actual := map[string][]string{}
	for _, f := range fs {
		actual[f.Signal.ID] = append(actual[f.Signal.ID], f.Policy.Code)
	}
	for _, t := range trials {
		if t.Class == "duplicate" || t.Class == "malformed" || t.Class == "permanent" {
			continue
		}
		sig, err := events.Parse(t.raw, demo.Main)
		check(err)
		found := false
		for _, code := range actual[sig.ID] {
			if code == t.Expected && !found {
				m.TP++
				found = true
			} else {
				m.FP++
			}
		}
		if t.Expected != "" && !found {
			m.FN++
		}
		if t.Expected == "" && len(actual[sig.ID]) == 0 {
			m.TN++
		}
	}
	m.Precision = float64(m.TP) / float64(max(1, m.TP+m.FP))
	m.Recall = float64(m.TP) / float64(max(1, m.TP+m.FN))
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	pct := func(p float64) int64 { return samples[int(math.Ceil(p*float64(len(samples))))-1] }
	m.P50us = pct(.5)
	m.P95us = pct(.95)
	m.P99us = pct(.99)
	enc := json.NewEncoder(os.Stdout)
	for _, r := range results {
		check(enc.Encode(r))
	}
	check(enc.Encode(m))
	if m.Duplicates != *rounds || m.Recovered != *rounds || m.DeadLetters != 2*(*rounds) || m.Created != 7*(*rounds) || m.FP+m.FN != 0 {
		os.Exit(1)
	}
}
