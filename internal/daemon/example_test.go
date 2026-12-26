package daemon_test

import (
	"context"
	"os"
	"strings"

	"github.com/cpanato/streamcontroller-hue/internal/daemon"
)

func ExampleServe() {
	if err := daemon.Serve(context.Background(), strings.NewReader(""), os.Stdout); err != nil {
		panic(err)
	}
	// Output: {"event":"hello","protocol":3}
}
