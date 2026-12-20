package metadata_test

import "time"

func chainFuture() time.Time {
	return time.Now().UTC().Add(time.Hour)
}
