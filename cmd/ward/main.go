// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"

	"github.com/pem-sh/ward/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "error:", err)
		// P1 uses a single failure code. P7 introduces the full set
		// (1 partial, 2 config, 3 auth, 4 quota).
		os.Exit(1)
	}
}
