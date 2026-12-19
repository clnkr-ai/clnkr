package responsebody

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestReadResponseBody(t *testing.T) {
	const limit = 1 << 20
	for _, n := range []int{limit - 1, limit, limit + 1, limit + 100} {
		r := strings.NewReader(strings.Repeat("x", n))
		b, e := ReadResponseBody(r)
		if n > limit {
			if b != nil || e == nil || n-r.Len() != limit+1 {
				t.Fatal(n, e, r.Len())
			}
		} else if len(b) != n || e != nil {
			t.Fatal(n, e)
		}
	}
	b, e := ReadResponseBody(
		io.MultiReader(strings.NewReader("x"), iotest.ErrReader(io.ErrUnexpectedEOF)),
	)
	if b != nil || !errors.Is(e, io.ErrUnexpectedEOF) {
		t.Fatal(b, e)
	}
}
