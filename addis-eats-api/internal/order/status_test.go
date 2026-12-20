package order

import "testing"

func TestStatusStringAndParse(t *testing.T) {
	cases := []struct {
		status Status
		str    string
	}{
		{StatusPlaced, "placed"},
		{StatusAccepted, "accepted"},
		{StatusCooking, "cooking"},
		{StatusOnTheWay, "on_the_way"},
		{StatusDelivered, "delivered"},
		{StatusCancelled, "cancelled"},
	}

	for _, tc := range cases {
		if got := tc.status.String(); got != tc.str {
			t.Errorf("%d.String() = %q, want %q", tc.status, got, tc.str)
		}
		parsed, err := ParseStatus(tc.str)
		if err != nil || parsed != tc.status {
			t.Errorf("ParseStatus(%q) = (%v, %v), want (%v, nil)", tc.str, parsed, err, tc.status)
		}
	}

	if _, err := ParseStatus("bogus"); err == nil {
		t.Error("ParseStatus(\"bogus\") expected error, got nil")
	}
}

func TestCanTransitionTo(t *testing.T) {
	cases := []struct {
		name string
		from Status
		to   Status
		want bool
	}{
		{"placed to accepted", StatusPlaced, StatusAccepted, true},
		{"placed to cancelled", StatusPlaced, StatusCancelled, true},
		{"placed to cooking", StatusPlaced, StatusCooking, false},
		{"accepted to cooking", StatusAccepted, StatusCooking, true},
		{"accepted to cancelled", StatusAccepted, StatusCancelled, false},
		{"cooking to on_the_way", StatusCooking, StatusOnTheWay, true},
		{"cooking to cancelled", StatusCooking, StatusCancelled, false},
		{"on_the_way to delivered", StatusOnTheWay, StatusDelivered, true},
		{"on_the_way to cancelled", StatusOnTheWay, StatusCancelled, false},
		{"delivered to cancelled", StatusDelivered, StatusCancelled, false},
		{"cancelled to accepted", StatusCancelled, StatusAccepted, false},
		{"cancelled to cancelled", StatusCancelled, StatusCancelled, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.from.CanTransitionTo(tc.to); got != tc.want {
				t.Errorf("%s -> %s = %v, want %v", tc.from, tc.to, got, tc.want)
			}
		})
	}
}
