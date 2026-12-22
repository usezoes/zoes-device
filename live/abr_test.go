package live

import (
	"testing"
	"time"
)

var lim = Limits{Min: 500_000, Start: 4_000_000, Max: 10_000_000, Pixels: 1206 * 2622, FPS: 60}

func TestFitKeepsTheFullPictureAtHighRatesAndShrinksItAtLowOnes(t *testing.T) {
	for _, c := range []struct {
		bitrate int
		want    float64
	}{{10_000_000, 1}, {3_000_000, 0.7}, {1_500_000, 0.5}, {1_000_000, 0.4}, {700_000, 0.35}, {500_000, 0.25}, {100_000, 0.15}} {
		if got := Fit(c.bitrate, lim.Pixels, lim.FPS); got != c.want {
			t.Errorf("Fit(%d) = %v, want %v", c.bitrate, got, c.want)
		}
	}
}

func TestAQueuedLinkDropsTheRateToWhatItDelivered(t *testing.T) {
	c := NewController(lim)
	got := c.Update(time.Unix(0, 0), Sample{Window: time.Second, AckedBytes: 250_000, SentBytes: 500_000, Delay: 600 * time.Millisecond})
	if got != 1_700_000 {
		t.Fatalf("got %d, want 85%% of the 2 Mbps delivered", got)
	}
}

func TestADelayOnAStillScreenSaysNothingOfWhatTheLinkCarries(t *testing.T) {
	c := NewController(lim)
	got := c.Update(time.Unix(0, 0), Sample{Window: time.Second, AckedBytes: 3_000, SentBytes: 9_000, Delay: 600 * time.Millisecond})
	if got != 2_800_000 {
		t.Fatalf("got %d, want one step down from 4 Mbps, not the 24 kbps the screen sent", got)
	}
}

func TestTheRateNeverFallsBelowTheFloor(t *testing.T) {
	c := NewController(lim)
	now := time.Unix(0, 0)
	for i := 0; i < 20; i++ {
		now = now.Add(2 * time.Second)
		c.Update(now, Sample{Window: time.Second, AckedBytes: 1000, Delay: time.Second})
	}
	if c.Bitrate() != lim.Min {
		t.Fatalf("got %d", c.Bitrate())
	}
}

func TestAClearLinkClimbsToTheCeiling(t *testing.T) {
	c := NewController(lim)
	now := time.Unix(0, 0)
	for i := 0; i < 60; i++ {
		now = now.Add(500 * time.Millisecond)
		c.Update(now, Sample{Window: 500 * time.Millisecond, AckedBytes: 1_000_000, Delay: 20 * time.Millisecond})
	}
	if c.Bitrate() != lim.Max {
		t.Fatalf("got %d", c.Bitrate())
	}
}

func TestARateThatFailedIsNotProbedAgainSoon(t *testing.T) {
	c := NewController(lim)
	now := time.Unix(0, 0)
	c.Update(now, Sample{Window: time.Second, AckedBytes: 375_000, SentBytes: 500_000, Delay: time.Second})
	after := c.Bitrate()
	for i := 0; i < 30; i++ {
		now = now.Add(500 * time.Millisecond)
		c.Update(now, Sample{Window: 500 * time.Millisecond, AckedBytes: 200_000, Delay: 20 * time.Millisecond})
	}
	if c.Bitrate() > 3_600_000 || c.Bitrate() <= after {
		t.Fatalf("got %d: should climb back but stay under 90%% of the 4 Mbps that failed", c.Bitrate())
	}
}

func TestNothingChangesWhileANewRateSettles(t *testing.T) {
	c := NewController(lim)
	now := time.Unix(0, 0)
	first := c.Update(now, Sample{Window: time.Second, AckedBytes: 250_000, SentBytes: 500_000, Delay: time.Second})
	if got := c.Update(now.Add(500*time.Millisecond), Sample{Window: time.Second, AckedBytes: 1000, Delay: time.Second}); got != first {
		t.Fatalf("changed again to %d before settling", got)
	}
}

func TestOvershootLearnsAnEncoderThatSendsMoreThanAsked(t *testing.T) {
	o := 1.0
	for range 8 {
		o = Overshoot(o, 1_300_000, 500_000)
	}
	if o < 2.5 || o > 2.6 {
		t.Fatalf("overshoot %.2f, want about 2.6", o)
	}
}

func TestOvershootKeepsWhatItLearnedWhileTheScreenIsStill(t *testing.T) {
	if o := Overshoot(2.6, 30_000, 190_000); o != 2.6 {
		t.Fatalf("overshoot %.2f, want 2.6 kept", o)
	}
}

func TestOvershootEasesOffOnceTheEncoderMeetsItsTarget(t *testing.T) {
	if o := Overshoot(2, 500_000, 500_000); o != 1.5 {
		t.Fatalf("overshoot %.2f, want 1.5", o)
	}
}

func TestASlowStartReachesAFastLinksCeilingInSeconds(t *testing.T) {
	c := NewController(Limits{Min: 500_000, Start: 1_000_000, Max: 10_000_000})
	now := time.Unix(0, 0)
	for i := 0; i < 16; i++ {
		now = now.Add(500 * time.Millisecond)
		c.Update(now, Sample{Window: 500 * time.Millisecond, AckedBytes: 100_000, Delay: 20 * time.Millisecond})
	}
	if c.Bitrate() != 10_000_000 {
		t.Fatalf("got %d after 8s", c.Bitrate())
	}
}

func TestOnceTheLinkCongestsTheRateClimbsSlowly(t *testing.T) {
	c := NewController(Limits{Min: 500_000, Start: 1_000_000, Max: 10_000_000})
	now := time.Unix(0, 0)
	c.Update(now, Sample{Window: time.Second, Delay: time.Second})
	start := c.Bitrate()
	for i := 0; i < 16; i++ {
		now = now.Add(500 * time.Millisecond)
		c.Update(now, Sample{Window: 500 * time.Millisecond, AckedBytes: 100_000, Delay: 20 * time.Millisecond})
	}
	if c.Bitrate() > start*2 {
		t.Fatalf("got %d from %d after 8s", c.Bitrate(), start)
	}
}

func TestAFarLinkThatKeepsUpReachesTheCeiling(t *testing.T) {
	c := NewController(Limits{Min: 500_000, Start: 1_000_000, Max: 10_000_000})
	now := time.Unix(0, 0)
	for i := 0; i < 30; i++ {
		now = now.Add(500 * time.Millisecond)
		c.Update(now, Sample{Window: 500 * time.Millisecond, AckedBytes: 100_000, Least: 160 * time.Millisecond, Delay: 580 * time.Millisecond})
	}
	if c.Bitrate() != 10_000_000 {
		t.Fatalf("got %d: a slow key frame among quick ones isn't a queue", c.Bitrate())
	}
}

func TestAFarLinkThatQueuesStillBacksOff(t *testing.T) {
	c := NewController(lim)
	now := time.Unix(0, 0)
	c.Update(now, Sample{Window: time.Second, AckedBytes: 250_000, Least: 160 * time.Millisecond, Delay: 200 * time.Millisecond})
	got := c.Update(now.Add(time.Second), Sample{Window: time.Second, AckedBytes: 250_000, SentBytes: 500_000, Least: 300 * time.Millisecond, Delay: 700 * time.Millisecond})
	if got != 1_700_000 {
		t.Fatalf("got %d, want 85%% of the 2 Mbps delivered", got)
	}
}

func TestALinkMovedToALongerRouteIsMeasuredAgain(t *testing.T) {
	c := NewController(lim)
	now := time.Unix(0, 0)
	far := Sample{Window: time.Second, AckedBytes: 400_000, SentBytes: 400_000, Least: 400 * time.Millisecond, Delay: 450 * time.Millisecond}
	c.Update(now, Sample{Window: time.Second, AckedBytes: 400_000, Least: 20 * time.Millisecond, Delay: 30 * time.Millisecond})
	if c.Update(now.Add(time.Second), far); c.Bitrate() >= lim.Start {
		t.Fatal("a sudden 400ms reads as a queue at first")
	}
	for i := 2; i < 180; i++ {
		c.Update(now.Add(time.Duration(i)*time.Second), far)
	}
	if c.Trip() != 400*time.Millisecond || c.Bitrate() != lim.Max {
		t.Fatalf("trip %v, %d bps", c.Trip(), c.Bitrate())
	}
}

func TestTheCapIsTheStepAtOrAboveWhatTheViewerDraws(t *testing.T) {
	for _, c := range []struct {
		drawn, long int
		want        float64
	}{{0, 2424, 1}, {1032, 2424, 0.45}, {1200, 2400, 0.5}, {4000, 2424, 1}, {10, 2424, 0.15}} {
		if got := Cap(c.drawn, c.long); got != c.want {
			t.Errorf("drawing %d of %d: scale %v, want %v", c.drawn, c.long, got, c.want)
		}
	}
}
