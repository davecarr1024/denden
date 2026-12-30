// Package readingage defines the age limit for plan readings used to choose a writer.
package readingage

import "time"

// Limit is the scheduler's lookback for plan readings.
const Limit = time.Hour
