package miz

import "testing"

const planMission = `mission =
{
	["theatre"] = "Caucasus",
	["coalition"] =
	{
		["blue"] =
		{
			["bullseye"] = { ["x"] = 0, ["y"] = 0, },
			["country"] =
			{
				[1] =
				{
					["plane"] = { ["group"] = { [1] = {
						["name"] = "Venom 1", ["task"] = "CAP", ["frequency"] = 251,
						["route"] = { ["points"] = { [1] = { ["x"] = 0, ["y"] = 0, ["alt"] = 100, }, [2] = { ["x"] = 0, ["y"] = 1852, ["alt"] = 1000, }, }, },
						["units"] = { [1] = { ["skill"] = "Client", ["type"] = "F-16C_50", ["onboard_num"] = "010", ["callsign"] = { ["name"] = "Venom11", }, }, },
					}, }, },
					["ship"] = { ["group"] = { [1] = {
						["name"] = "CSG",
						["route"] = { ["points"] = { [1] = { ["task"] = { ["params"] = { ["tasks"] = {
							[1] = { ["params"] = { ["action"] = { ["id"] = "ActivateBeacon", ["params"] = { ["channel"] = 72, ["modeChannel"] = "X", ["callsign"] = "STN", }, }, }, },
							[2] = { ["params"] = { ["action"] = { ["id"] = "ActivateICLS", ["params"] = { ["channel"] = 11, }, }, }, },
						}, }, }, }, }, },
						["units"] = { [1] = { ["type"] = "CVN_75", ["name"] = "Truman", }, },
					}, }, },
				},
			},
		},
		["red"] =
		{
			["country"] =
			{
				[1] =
				{
					["vehicle"] = { ["group"] = { [1] = {
						["name"] = "SAM ambush", ["hidden"] = true,
						["units"] = { [1] = { ["type"] = "Kub", ["x"] = 1852, ["y"] = 0, }, [2] = { ["type"] = "Kub", ["x"] = 1852, ["y"] = 0, }, },
					}, }, },
				},
			},
		},
	},
}`

func TestReadPlan(t *testing.T) {
	p, err := ReadPlan(writeMiz(t, planMission))
	if err != nil {
		t.Fatal(err)
	}
	if p.Side != "blue" || len(p.Flights) != 1 || len(p.Enemies) != 1 || len(p.Ships) != 1 {
		t.Fatalf("plan: %+v", p)
	}
	f := p.Flights[0]
	if f.Seats[0].Tail != "010" || f.Seats[0].Callsign != "Venom11" || f.Route[1].BearingT != 90 || f.Route[1].DistNm != 1 {
		t.Errorf("flight: %+v", f)
	}
	e := p.Enemies[0]
	if !e.Hidden || e.Types != "2 x Kub" || e.BullDeg != 0 || e.BullNm != 1 {
		t.Errorf("enemy: %+v", e)
	}
	if s := p.Ships[0]; s.TACAN != "72X STN" || s.ICLS != "11" {
		t.Errorf("ship: %+v", s)
	}
}
