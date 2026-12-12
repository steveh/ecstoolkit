package ecstoolkit

import (
	"context"
	"log/slog"
	"os"
	"os/signal"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/steveh/ecstoolkit/executor"
)

func exampleTarget() executor.Target {
	taskARN, _ := arn.Parse("arn:aws:ecs:us-east-1:123456789012:task/mycluster/1234567890abcdef")

	return executor.Target{
		ClusterName:   "mycluster",
		TaskARN:       taskARN,
		ContainerName: "mycontainer",
	}
}

//nolint:testableexamples // needs AWS credentials, so it has no Output to check
func Example_shell() {
	// Cancelling ctx ends the session; here Ctrl-C cancels it.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	cfg, _ := config.LoadDefaultConfig(ctx)

	exec := executor.New(cfg, slog.Default())

	_ = exec.Shell(ctx, &executor.ShellOptions{
		Target:  exampleTarget(),
		Command: []string{"bash"},
	})
}

//nolint:testableexamples // needs AWS credentials, so it has no Output to check
func Example_portForward() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	cfg, _ := config.LoadDefaultConfig(ctx)

	exec := executor.New(cfg, slog.Default())

	_ = exec.PortForward(ctx, &executor.PortForwardOptions{
		Target:     exampleTarget(),
		RemotePort: 3000,
		LocalPort:  8080,
	})
}
