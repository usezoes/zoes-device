package live

import (
	"math"
	"time"
)

// Limits bound what the controller picks for one viewer of one device.
type Limits struct {
	Min, Start, Max int
	// Pixels is the screen's area; with FPS it decides how far the picture must shrink to hold the frame rate.
	Pixels int
	FPS    int
	// Drawn is the picture's long side in pixels as the viewer draws it, until it says otherwise; 0 is unknown.
	Drawn int
}

// bitsPerPixel is what VideoToolbox needs per pixel per frame to hold 60 fps through a scroll: below it, the encoder
// drops frames to meet the bitrate (measured on an iPhone 17 simulator, docs/measurements.md).
const bitsPerPixel = 0.03

// Fit is the largest scale, in steps of 0.05 between 0.15 and 1, at which bitrate still carries fps frames a second.
func Fit(bitrate, pixels, fps int) float64 {
	s := math.Sqrt(float64(bitrate) / (bitsPerPixel * float64(pixels) * float64(fps)))
	s = math.Floor(s*20) / 20
	return min(1, max(0.15, s))
}

// Cap is the largest scale worth sending a viewer that draws the picture drawn pixels along a screen long pixels
// long: the step of 0.05 at or above it. A viewer that hasn't said gets 1.
func Cap(drawn, long int) float64 {
	if drawn <= 0 || long <= 0 {
		return 1
	}
	return min(1, max(0.15, math.Ceil(float64(drawn)/float64(long)*20)/20))
}

// Sample is what one viewer's link did over the last window.
type Sample struct {
	Window time.Duration
	// AckedBytes is what the client confirmed receiving in the window.
	AckedBytes int
	// SentBytes is AckedBytes and what was still on its way as the window ended.
	SentBytes int
	// Delay is the longest a frame took from being sent to being acknowledged.
	Delay time.Duration
	// Least is the shortest a frame took to be acknowledged, or 0 if none was.
	Least time.Duration
	// Backlog is the client's decode queue.
	Backlog int
	// Dropped is how many frames the server dropped to keep the delay bounded.
	Dropped int
}

const (
	// congestedDelay is how far over the link's trip a frame may run before the link counts as congested.
	congestedDelay = 250 * time.Millisecond
	// standing is how far over the trip a window's quickest frame must run too. A key frame, or a packet sent again,
	// is slow on its own and those after it aren't; behind a queue every frame is.
	standing       = 50 * time.Millisecond
	congestedQueue = 8
	// The trip is looked for again this often, so a link that moves to a longer route isn't congested for good.
	tripFor    = 10 * time.Second
	settle     = time.Second
	probeAfter = 4 * time.Second
	// Until the link first congests, the rate doubles after a short clear spell, so a low start, picked so slow
	// links don't open frozen, reaches a fast link's ceiling in seconds instead of half a minute.
	slowStartAfter = 500 * time.Millisecond
	// A rate that failed isn't probed again for a while, so the controller doesn't oscillate around it.
	failedFor = 20 * time.Second
)

// Controller picks a viewer's bitrate: it backs off fast to what the link delivered when frames queue up, and
// creeps back up while the link keeps up.
type Controller struct {
	lim        Limits
	bitrate    int
	congested  bool
	clearSince time.Time
	holdUntil  time.Time
	failed     int
	failedTill time.Time
	// trips are the shortest delays seen since tripSince and in the stretch before it.
	trips     [2]time.Duration
	tripSince time.Time
}

func NewController(lim Limits) *Controller {
	return &Controller{lim: lim, bitrate: min(lim.Max, max(lim.Min, lim.Start))}
}

func (c *Controller) Bitrate() int { return c.bitrate }

// Trip is how long a frame takes on an empty link: a machine far away is slow to answer without being congested.
func (c *Controller) Trip() time.Duration {
	if c.trips[1] == 0 || c.trips[0] != 0 && c.trips[0] < c.trips[1] {
		return c.trips[0]
	}
	return c.trips[1]
}

func (c *Controller) took(now time.Time, least time.Duration) {
	if now.Sub(c.tripSince) >= tripFor && c.trips[0] != 0 {
		c.trips, c.tripSince = [2]time.Duration{0, c.trips[0]}, now
	}
	if least > 0 && (c.trips[0] == 0 || least < c.trips[0]) {
		c.trips[0] = least
	}
}

// Update takes the last window and returns the bitrate to stream at.
func (c *Controller) Update(now time.Time, s Sample) int {
	c.took(now, s.Least)
	if now.Before(c.holdUntil) {
		return c.bitrate
	}
	queued := s.Delay > c.Trip()+congestedDelay && (s.Least == 0 || s.Least > c.Trip()+standing)
	if queued || s.Backlog > congestedQueue || s.Dropped > 0 {
		next := int(float64(c.bitrate) * 0.7)
		// A screen that was nearly still sent too little to show what the link carries.
		busy := float64(s.SentBytes*8) >= float64(c.bitrate)/2*s.Window.Seconds()
		if s.Window > 0 && s.AckedBytes > 0 && busy {
			delivered := int(float64(s.AckedBytes*8) / s.Window.Seconds() * 0.85)
			next = min(next, delivered)
		}
		c.congested = true
		c.failed, c.failedTill = c.bitrate, now.Add(failedFor)
		c.bitrate = max(c.lim.Min, next)
		c.holdUntil = now.Add(settle)
		c.clearSince = time.Time{}
		return c.bitrate
	}
	if c.clearSince.IsZero() {
		c.clearSince = now
		return c.bitrate
	}
	after, step := probeAfter, 1.3
	if !c.congested {
		after, step = slowStartAfter, 2
	}
	if now.Sub(c.clearSince) < after {
		return c.bitrate
	}
	target := int(float64(c.bitrate) * step)
	if now.Before(c.failedTill) {
		target = min(target, int(float64(c.failed)*0.9))
	}
	if target > c.bitrate*11/10 {
		c.bitrate = min(c.lim.Max, target)
		c.holdUntil = now.Add(settle)
	}
	c.clearSince = now
	return c.bitrate
}

// Overshoot follows how far an encoder runs over the bitrate it was asked for. Some, like the Android emulator's
// software encoder, send several times a low target; asking them for less is the only way to fit a slow link.
// A window that sent under half the ask says nothing about the encoder, only that the screen was still, so it keeps
// what was learned; that way the next scroll doesn't start over.
func Overshoot(prev, sentBps float64, asked int) float64 {
	if sentBps < float64(asked)/2 {
		return prev
	}
	r := max(1, sentBps/float64(asked))
	return min(4, max(1, prev*0.5+r*0.5))
}
