/*
 * Tencent is pleased to support the open source community by making
 * trpc-agent-naming-polarismesh available.
 *
 * Copyright (C) 2026 Tencent. All rights reserved.
 *
 * trpc-agent-naming-polarismesh is licensed under the Apache License Version 2.0.
 */

package agent

import "context"

type catalogTokenKey struct{}

func withCatalogToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, catalogTokenKey{}, token)
}

func catalogToken(ctx context.Context) (string, bool) {
	token, ok := ctx.Value(catalogTokenKey{}).(string)
	return token, ok
}
