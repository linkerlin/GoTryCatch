package errtypes

import (
	"errors"
	"io"
	"log/slog"
	"testing"
)

func BenchmarkNewValidationError(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = NewValidationError("email", "invalid", 1001)
	}
}

func BenchmarkDatabaseError_ToJSON(b *testing.B) {
	err := NewDatabaseError("SELECT", "users", errors.New("conn refused"))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, jerr := err.ToJSON(); jerr != nil {
			b.Fatal(jerr)
		}
	}
}

func BenchmarkDatabaseError_MarshalJSON(b *testing.B) {
	err := NewDatabaseError("SELECT", "users", errors.New("conn refused"))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, jerr := err.MarshalJSON(); jerr != nil {
			b.Fatal(jerr)
		}
	}
}

func BenchmarkDatabaseError_LogValue(b *testing.B) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	err := NewDatabaseError("SELECT", "users", errors.New("conn refused"))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		logger.Error("query failed", "err", err)
	}
}
