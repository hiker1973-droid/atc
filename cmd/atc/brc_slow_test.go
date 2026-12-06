package main

import "testing"

func TestSplitBRC(t *testing.T) {
	pre, brc, post, ok := splitBRC("Raider 331, Union Marshal, signal Charlie, BRC zero... nine... six, altimeter two nine nine two.")
	if !ok || pre != "Raider 331, Union Marshal, signal Charlie," || brc != "BRC zero... nine... six" || post != ", altimeter two nine nine two." {
		t.Fatalf("got %q | %q | %q (%v)", pre, brc, post, ok)
	}
	if _, _, _, ok := splitBRC("Raider 331, copy checkin."); ok {
		t.Error("split a line with no BRC")
	}
}

// A lone "." after the BRC (the usual end of a BRC line) used to be rendered
// as its own clip: the stutter after the digits.
func TestBRCSegmentsDropStrayPunctuation(t *testing.T) {
	pre, brc, post, _ := splitBRC("Union Marshal, all aircraft, BRC two... seven... three.")
	_, b, p := brcSegmentText(pre, brc, post)
	if p != "" || b != "BRC two... seven... three." {
		t.Errorf("got brc %q post %q", b, p)
	}
	pre, brc, post, _ = splitBRC("Raider 331, signal Charlie, BRC zero... nine... six, altimeter two nine nine two.")
	_, b, p = brcSegmentText(pre, brc, post)
	if p != "altimeter two nine nine two." || b != "BRC zero... nine... six" {
		t.Errorf("got brc %q post %q", b, p)
	}
}
