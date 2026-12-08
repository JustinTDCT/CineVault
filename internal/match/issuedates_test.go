package match

import (
	"testing"

	"github.com/JustinTDCT/CineVault/internal/comicvine"
)

func TestDatedIssues(t *testing.T) {
	got := DatedIssues([]comicvine.IssueDate{
		{Number: "1", StoreDate: "1988-01-12", CoverDate: "1988-03-01"},
		{Number: "2", CoverDate: "1988-04-01"},
		{Number: "2.5", CoverDate: "1988-04-15"},
		{Number: "1/2", CoverDate: "1987-12-01"},
		{Number: "Annual", CoverDate: "1989-01-01"},
		{Number: "3"},
	})
	if len(got) != 4 {
		t.Fatalf("%+v", got)
	}
	if got[0].Track != 100 || got[0].Precision != "day" || got[0].Date.Format("2006-01-02") != "1988-01-12" {
		t.Errorf("on-sale day wins %+v", got[0])
	}
	if got[1].Track != 200 || got[1].Precision != "month" || got[1].Date.Format("2006-01-02") != "1988-04-01" {
		t.Errorf("cover month %+v", got[1])
	}
	if got[2].Track != 250 || got[2].Date.Day() != 1 || got[3].Track != 50 {
		t.Errorf("half issues %+v %+v", got[2], got[3])
	}
}
