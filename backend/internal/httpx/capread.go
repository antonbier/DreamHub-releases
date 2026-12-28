package httpx

import (
	"errors"
	"io"
)

// ErrAnswerTooLarge is what a capped answer reads as once it goes past its
// limit: a broken or hostile server must not fill the memory of a small
// appliance, and a cut-off answer must not pass for a whole one.
var ErrAnswerTooLarge = errors.New("the answer is too large")

// CapReader reads at most max bytes of r; one byte more is ErrAnswerTooLarge
// instead of a silent cut.
func CapReader(r io.Reader, max int64) io.Reader { return &capReader{r: r, n: max} }

type capReader struct {
	r io.Reader
	n int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.n <= 0 {
		var b [1]byte
		k, err := c.r.Read(b[:])
		if k > 0 {
			return 0, ErrAnswerTooLarge
		}
		return 0, err
	}
	if int64(len(p)) > c.n {
		p = p[:c.n]
	}
	k, err := c.r.Read(p)
	c.n -= int64(k)
	return k, err
}
