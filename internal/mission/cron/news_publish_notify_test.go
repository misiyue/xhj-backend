package cron

import (
	"testing"

	"github.com/gzydong/go-chat/internal/repository/model"
)

func TestLatestPublishedByCategory(t *testing.T) {
	rows := []*model.AppNews{
		{Id: 3, CategoryId: 2, Title: "newer-2"},
		{Id: 2, CategoryId: 1, Title: "newer-1"},
		{Id: 1, CategoryId: 2, Title: "older-2"},
		nil,
	}

	got := latestPublishedByCategory(rows)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].CategoryId != 2 || got[0].Title != "newer-2" {
		t.Fatalf("first = %+v", got[0])
	}
	if got[1].CategoryId != 1 || got[1].Title != "newer-1" {
		t.Fatalf("second = %+v", got[1])
	}
}
