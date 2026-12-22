package lobby

import (
	"context"

	"github.com/google/uuid"
)

// MateLookup returns other accounts that share the viewer's active mascot room.
// The hub calls it without the hub lock. It must not log ids. Nil disables has_friend.
type MateLookup func(ctx context.Context, viewer uuid.UUID) map[uuid.UUID]struct{}