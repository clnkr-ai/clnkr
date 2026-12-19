package responsebody

import (
	"errors"
	"io"
)

func ReadResponseBody(r io.Reader) ([]byte, error) {
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if len(data) > limit {
		return nil, errors.New("response body exceeds 1 MiB")
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}
