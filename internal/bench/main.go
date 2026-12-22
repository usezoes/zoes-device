// Command bench is a viewer without a browser: it reads a device's stream like the page does, optionally through a
// link capped at -kbps, drives a scroll, and reports frame gaps and what the server's rate control did.
//
//	go run ./internal/bench -url http://127.0.0.1:PORT/TOKEN/ -device UDID -sec 30 -kbps 1500 -motion
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/url"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

func main() {
	base := flag.String("url", "", "the page's address, as zoes-device serve prints it")
	dev := flag.String("device", "", "device id")
	sec := flag.Int("sec", 20, "seconds to run")
	kbps := flag.Int("kbps", 0, "cap the link at this many kilobits a second; 0 is uncapped")
	motion := flag.Bool("motion", true, "scroll the screen up and down while measuring")
	query := flag.String("query", "", "what to ask the stream for, as the page's address does: bitrate=12000000")
	flag.Parse()
	u, err := url.Parse(strings.TrimSuffix(*base, "/") + "/api/devices/" + url.PathEscape(*dev) + "/stream")
	if err != nil {
		log.Fatal(err)
	}
	u.Scheme = strings.Replace(u.Scheme, "http", "ws", 1)
	u.RawQuery = *query
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*sec+10)*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPHeader: map[string][]string{"Origin": {strings.Replace(u.Scheme, "ws", "http", 1) + "://" + u.Host}}})
	if err != nil {
		log.Fatal(err)
	}
	c.SetReadLimit(64 << 20)
	var lastSeq atomic.Uint32
	send := func(v any) {
		b, _ := json.Marshal(v)
		c.Write(ctx, websocket.MessageText, b)
	}
	go func() {
		for range time.Tick(100 * time.Millisecond) {
			send(map[string]any{"type": "ack", "seq": lastSeq.Load()})
		}
	}()
	start := time.Now()
	if *motion {
		go func() {
			time.Sleep(2 * time.Second)
			for up := true; time.Since(start) < time.Duration(*sec)*time.Second; up = !up {
				y0, y1 := 0.75, 0.3
				if !up {
					y0, y1 = y1, y0
				}
				send(map[string]any{"type": "touch", "phase": "down", "x": 0.5, "y": y0})
				for i := 1; i <= 30; i++ {
					time.Sleep(16 * time.Millisecond)
					send(map[string]any{"type": "touch", "phase": "move", "x": 0.5, "y": y0 + (y1-y0)*float64(i)/30})
				}
				send(map[string]any{"type": "touch", "phase": "up", "x": 0.5, "y": y1})
				time.Sleep(150 * time.Millisecond)
			}
		}()
	}
	type second struct {
		bytes, frames int
		stats         map[string]any
	}
	var secs []second
	var gaps []float64
	var last time.Time
	var keys int
	for time.Since(start) < time.Duration(*sec)*time.Second {
		t, b, err := c.Read(ctx)
		if err != nil {
			log.Fatal(err)
		}
		i := int(time.Since(start) / time.Second)
		for len(secs) <= i {
			secs = append(secs, second{})
		}
		if t == websocket.MessageText {
			var m map[string]any
			json.Unmarshal(b, &m)
			if m["type"] == "stats" {
				secs[i].stats = m
			} else if m["type"] == "error" {
				log.Fatal(m["message"])
			}
			continue
		}
		if *kbps > 0 {
			time.Sleep(time.Duration(len(b)*8) * time.Millisecond / time.Duration(*kbps))
		}
		now := time.Now()
		lastSeq.Store(binary.BigEndian.Uint32(b[1:]))
		if b[0]&1 == 1 {
			keys++
		}
		// The first two seconds are the stream starting up; gaps count from then.
		if !last.IsZero() && now.Sub(start) > 2*time.Second {
			gaps = append(gaps, float64(now.Sub(last).Microseconds())/1000)
		}
		last = now
		secs[i].bytes += len(b)
		secs[i].frames++
	}
	fmt.Println("sec  fps  Mbps(recv)  server: bitrate scale delay dropped")
	for i, s := range secs {
		st := ""
		if s.stats != nil {
			st = fmt.Sprintf("%.2f  %.2f  %4.0fms  %v", s.stats["bitrate"].(float64)/1e6, s.stats["scale"], s.stats["delayMs"], s.stats["dropped"])
		}
		fmt.Printf("%3d  %3d  %6.2f      %s\n", i, s.frames, float64(s.bytes*8)/1e6, st)
	}
	sort.Float64s(gaps)
	over := 0
	for _, g := range gaps {
		if g > 50 {
			over++
		}
	}
	if len(gaps) > 0 {
		fmt.Printf("gaps after 2s: p50 %.1f p95 %.1f p99 %.1f max %.1f, over 50ms %d, keyframes %d\n",
			gaps[len(gaps)/2], gaps[len(gaps)*95/100], gaps[len(gaps)*99/100], gaps[len(gaps)-1], over, keys)
	}
}
