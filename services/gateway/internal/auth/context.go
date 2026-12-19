package auth

import "context"

type actorKey struct{}

type actor struct {
	subject string
	role    string
}

// WithActor stores the authenticated control-plane identity.
func WithActor(ctx context.Context, subject, role string) context.Context {
	return context.WithValue(ctx, actorKey{}, actor{subject: subject, role: role})
}

// Subject returns the JWT sub, or an empty string.
func Subject(ctx context.Context) string {
	value, _ := ctx.Value(actorKey{}).(actor)
	return value.subject
}

// Role returns the JWT role, or an empty string.
func Role(ctx context.Context) string {
	value, _ := ctx.Value(actorKey{}).(actor)
	return value.role
}
