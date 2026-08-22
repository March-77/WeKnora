package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	githubplugin "github.com/Tencent/WeKnora-plugin-github"
	pluginsdk "github.com/Tencent/WeKnora/sdk/plugin"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	host, err := pluginsdk.DialHost(ctx)
	if err != nil {
		log.Fatal(err)
	}
	defer host.Close()
	service, err := githubplugin.NewService(host)
	if err != nil {
		log.Fatal(err)
	}
	if err := pluginsdk.Serve(ctx, service); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
