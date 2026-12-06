// Offline packaging utility for the developer's verified Windows staging tree.
package main

import (
	"aigateway/internal/toolchain"
	"context"
	"fmt"
	"os"
	"os/signal"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "packportable BASE_BUILD.zip ABSOLUTE_MSYS2_ROOT OUTPUT.zip")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if e := toolchain.PackPortable(ctx, os.Args[1], os.Args[2], os.Args[3]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
	fmt.Println("Portable ZIP assembled; run native smoke tests before release.")
}
