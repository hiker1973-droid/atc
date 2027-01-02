package miz

import (
	"math"
	"strings"
	"testing"
)

// Ramstein Raid: fog to 600 m, 1500 m of visibility, under "visibility 80 km".
func TestReadMizWeatherFog(t *testing.T) {
	const two = `["fog2"] = { ["mode"] = 4, ["manual"] = {
		[1] = { ["time"] = 3600, ["visibility"] = 9000, ["thickness"] = 100, }, -- end of [1]
		[2] = { ["time"] = 0, ["visibility"] = 1500, ["thickness"] = 600, }, -- end of [2]
	}, -- end of ["manual"]
	}, -- end of ["fog2"]
	`
	bare := strings.NewReplacer(`["`, "", `"]`, "").Replace(two)
	auto := `["fog2"] = { ["mode"] = 4, }, -- end of ["fog2"]
	`
	empty := `["fog2"] = { ["manual"] = {}, ["mode"] = 4, },
	`
	at := func(mission, key, fog string) Weather {
		m := strings.Replace(mission, key, fog+key, 1)
		if m == mission {
			t.Fatalf("no %s in the test mission", key)
		}
		w, err := ReadMizWeather(writeMiz(t, m))
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	for name, w := range map[string]Weather{
		"bracketed": at(bracketedMission, `["qnh"]`, two), "bare": at(bareMission, `enable_fog = false`, bare)} {
		if math.Abs(w.VisNm-1500/1852.0) > 0.01 || math.Abs(w.FogTopFt-1968.5) > 1 {
			t.Errorf("%s: vis %.2f top %.0f", name, w.VisNm, w.FogTopFt)
		}
		if w.VisAtFt(780) != w.VisNm || math.Abs(w.VisAtFt(2400)-80000/1852.0) > 0.01 {
			t.Errorf("%s: field %.2f, above the fog %.2f", name, w.VisAtFt(780), w.VisAtFt(2400))
		}
	}
	for name, fog := range map[string]string{"automatic": auto, "empty": empty} {
		if w := at(bracketedMission, `["qnh"]`, fog); math.Abs(w.VisNm-80000/1852.0) > 0.01 || w.FogTopFt != 0 {
			t.Errorf("%s: vis %.2f top %.0f", name, w.VisNm, w.FogTopFt)
		}
	}
}
