// Package feed adapts independent external providers to the same bounded
// channel consumed by simulation. Failed polls never replace a good snapshot.
package feed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
)

const agent = "BurtingtonLiftTracker/0.1 (+https://github.com/Leosly7663/BurtingtonLiftTracker)"

var client = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 20 * time.Second, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: time.Minute}}

type httpFailure struct {
	status int
	delay  time.Duration
}

func (e httpFailure) Error() string { return fmt.Sprintf("upstream HTTP %d", e.status) }
func statusErr(res *http.Response) error {
	raw := res.Header.Get("Retry-After")
	seconds, _ := strconv.Atoi(raw)
	delay := time.Duration(seconds) * time.Second
	if at, err := http.ParseTime(raw); err == nil {
		delay = time.Until(at)
	}
	return httpFailure{res.StatusCode, delay}
}
func fetch(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("bad feed URL")
	}
	req.Header.Set("User-Agent", agent)
	res, err := client.Do(req)
	if err != nil {
		// Do not log request URLs. Ontario 511 requires a query-string credential.
		var e *url.Error
		if errors.As(err, &e) {
			return nil, e.Err
		}
		return nil, errors.New("feed request failed")
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		return nil, statusErr(res)
	}
	return res, nil
}
func send(ctx context.Context, out chan<- core.Input, in core.Input) bool {
	in.At = time.Now().UTC()
	select {
	case out <- in:
		return true
	case <-ctx.Done():
		return false
	}
}

type job struct {
	name     string
	interval time.Duration
	run      func(context.Context) error
}

func poll(name, address string, every time.Duration, decode func(io.Reader) (core.Input, error), out chan<- core.Input) job {
	return job{name, every, func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		res, err := fetch(ctx, address)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		body := &io.LimitedReader{R: res.Body, N: 32 << 20}
		in, err := decode(body)
		if err != nil {
			return err
		}
		if body.N == 0 {
			return errors.New("oversize snapshot")
		}
		if !send(ctx, out, in) {
			return ctx.Err()
		}
		return nil
	}}
}
func (j job) loop(ctx context.Context) {
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := j.run(ctx)
		if ctx.Err() != nil {
			return
		}
		delay := j.interval
		if err == nil {
			backoff = 5 * time.Second
			slog.Info("snapshot ingested", "source", j.name)
		} else {
			if time.Since(start) > 2*time.Minute {
				backoff = 5 * time.Second
			}
			delay = backoff + rand.N(time.Second*3)
			backoff = min(2*backoff, 5*time.Minute)
			if j.interval > 0 {
				delay = max(delay, j.interval)
			}
			var he httpFailure
			if errors.As(err, &he) {
				delay = max(delay, he.delay)
				if he.status == 401 || he.status == 403 {
					delay = max(delay, 15*time.Minute)
				}
			}
			slog.Warn("feed unavailable", "source", j.name, "error", err, "retry_in", delay)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

type Options struct {
	AIS                  string
	PelyrKey, OntarioKey string
	Region               core.Box
}

func (o Options) Stream(ctx context.Context, out chan<- core.Input) error {
	b := o.Region
	jobs := []job{
		poll("HOPA", hopaURL, 15*time.Minute, parseHOPA, out),
		poll("Burlington", arcURL(burlington, b), 5*time.Minute, func(r io.Reader) (core.Input, error) { return parseCity(r, "Burlington") }, out),
		poll("Hamilton", arcURL(hamilton, b), 5*time.Minute, func(r io.Reader) (core.Input, error) { return parseCity(r, "Hamilton") }, out),
	}
	if o.OntarioKey != "" {
		jobs = append(jobs, poll("Ontario511", ontario+"?format=json&key="+url.QueryEscape(o.OntarioKey), 2*time.Minute, func(r io.Reader) (core.Input, error) { return parse511(r, b) }, out))
	}
	switch o.AIS {
	case "openwaters":
		jobs = append(jobs, job{"Open Waters", 0, func(ctx context.Context) error { return openWaters(ctx, b, out) }})
	case "pelyr":
		if o.PelyrKey == "" {
			return errors.New("set PELYR_KEY to use Pelyr")
		}
		jobs = append(jobs, job{"Pelyr", 0, func(ctx context.Context) error { return pelyr(ctx, b, o.PelyrKey, out) }})
	default:
		return errors.New("--ais must be openwaters or pelyr")
	}
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Go(func() { j.loop(ctx) })
	}
	defer wg.Wait()
	ticks := time.NewTicker(15 * time.Second)
	defer ticks.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticks.C:
			if !send(ctx, out, core.Input{}) {
				return ctx.Err()
			}
		}
	}
}
