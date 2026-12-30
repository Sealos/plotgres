package main

import (
	"context"
	"errors"
)

// inNode does nothing here: JavaScript has other ways to run the server, internal/demo and internal/nodehost.
const inNode = "in-node"

func serveInNode(context.Context) error { return errors.New(usage) }
