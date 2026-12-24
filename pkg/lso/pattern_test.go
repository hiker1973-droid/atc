package lso

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
)

// casePattern flies a Case I pattern around a ship steaming north at the
// origin (ship frame: north = along BRC, east = starboard) and feeds it to
// the tracker's history. abeamNm sets the downwind; ninetyFt the height
// through the final turn's middle. It returns the time at the ramp.
func casePattern(t *Tracker, cs string, abeamNm, ninetyFt float64) time.Time {
	s := Ship{Lat: 42, Lon: 41, HeadingDeg: 0}
	at := time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)
	const v, dt = 70.0, 0.25
	n, e := -4*mPerNm, 0.0
	hdg, ft := 0.0, 800.0
	emit := func() {
		lat := s.Lat + n/mPerDegLat
		lon := s.Lon + e/(111320*math.Cos(s.Lat*math.Pi/180))
		t.record(cs, s, Sample{At: at, Lat: lat, Lon: lon, AltM: ft / ftPerM}, hdg, true)
		at = at.Add(time.Duration(dt * float64(time.Second)))
	}
	step := func() {
		de, dn := unit(hdg)
		e += de * v * dt
		n += dn * v * dt
		emit()
	}
	// Initial up the wake to 1/2 nm past the bow, level at 800.
	for n < 0.5*mPerNm {
		step()
	}
	// Break: a level-ish 180 to port, its diameter the abeam distance.
	r := abeamNm * mPerNm / 2
	turn := func(deg, toFt float64) {
		rate := v / r * 180 / math.Pi // deg/s
		steps := int(deg / rate / dt)
		from := ft
		for i := 0; i < steps; i++ {
			hdg = math.Mod(hdg-rate*dt+360, 360)
			ft = from + (toFt-from)*float64(i+1)/float64(steps)
			step()
		}
	}
	turn(180, 600)
	// Downwind to 1/2 nm past the stern.
	for n > -0.5*mPerNm {
		step()
	}
	// The final turn, 189 degrees to the landing axis, through ninetyFt.
	turn(99, ninetyFt)
	turn(90, 330)
	// 16 s in the groove, then the ramp.
	for i := 0; i < int(16/dt); i++ {
		ft -= 2.4
		step()
	}
	return at.Add(-time.Duration(dt * float64(time.Second)))
}

func TestPatternByTheBook(t *testing.T) {
	tr := NewTracker(NimitzParams())
	end := casePattern(tr, "Raider 302", 1.2, 475)
	p := tr.pattern("Raider 302", end)
	if !p.HasInitial || math.Abs(p.InitialFt-800) > 5 {
		t.Errorf("initial %+v", p)
	}
	if !p.HasBreak || p.BreakFt < 700 || p.BreakFt > 800 {
		t.Errorf("break %.0f", p.BreakFt)
	}
	if !p.HasAbeam || math.Abs(p.AbeamNm-1.2) > 0.1 || math.Abs(p.AbeamFt-600) > 5 {
		t.Errorf("abeam %.2f nm %.0f ft", p.AbeamNm, p.AbeamFt)
	}
	if !p.HasNinety || math.Abs(p.NinetyFt-475) > 40 {
		t.Errorf("90 %.0f", p.NinetyFt)
	}
	// The groove starts within 10 degrees of the axis: the end of the turn
	// (~1.5 s here) counts, as real tracks wander 2-8 degrees in the groove.
	if !p.HasGroove || p.GrooveS < 15.5 || p.GrooveS > 18.5 {
		t.Errorf("groove %.1f s", p.GrooveS)
	}
	if f := p.Faults(); len(f) != 0 {
		t.Errorf("by the book, faults %v (%s)", f, p)
	}
}

func TestPatternWideAndHigh(t *testing.T) {
	tr := NewTracker(NimitzParams())
	end := casePattern(tr, "Raider 302", 1.9, 650)
	f := strings.Join(tr.pattern("Raider 302", end).Faults(), "; ")
	for _, want := range []string{"wide abeam", "high at the 90"} {
		if !strings.Contains(f, want) {
			t.Errorf("faults %q lack %q", f, want)
		}
	}
}

// A straight-in (Case III, or a long final) has no downwind: no pattern but
// the groove.
func TestPatternStraightIn(t *testing.T) {
	tr := NewTracker(NimitzParams())
	s := Ship{Lat: 42, Lon: 41, HeadingDeg: 0}
	at := time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)
	axis := NimitzParams().AngledDeckDeg + 360
	de, dn := unit(axis)
	for i := 0; i < 200; i++ {
		d := 6*mPerNm - float64(i)*70*0.25
		lat := s.Lat - dn*d/mPerDegLat
		lon := s.Lon - de*d/(111320*math.Cos(s.Lat*math.Pi/180))
		tr.record("Raider 302", s, Sample{At: at, Lat: lat, Lon: lon, AltM: 300}, axis, true)
		at = at.Add(250 * time.Millisecond)
	}
	p := tr.pattern("Raider 302", at)
	if p.HasAbeam || p.HasNinety || p.HasBreak || p.HasInitial || len(p.Faults()) != 0 {
		t.Errorf("straight-in: %+v", p)
	}
}

// historyFrom loads a logged "Paddles: pass pattern" track (metres astern :
// metres to port : feet : knots) into the tracker and returns its last time.
func historyFrom(tr *Tracker, cs, track string) time.Time {
	at := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	var h []patSample
	for _, seg := range strings.Split(track, "|") {
		var v [4]float64
		for i, x := range strings.Split(seg, ":") {
			v[i], _ = strconv.ParseFloat(x, 64)
		}
		smp := patSample{aft: v[0], port: v[1], ft: v[2]}
		if n := len(h); n > 0 {
			da, dp := v[0]-h[n-1].aft, v[1]-h[n-1].port
			smp.trackRel = math.Mod(math.Atan2(-dp, -da)*180/math.Pi+360, 360)
			if v[3] > 0 {
				at = at.Add(time.Duration(math.Hypot(da, dp) / (v[3] * mpsPerKt) * float64(time.Second)))
			}
		}
		smp.at = at
		h = append(h, smp)
	}
	if tr.hist == nil {
		tr.hist = make(map[string][]patSample)
	}
	tr.hist[cs] = h
	return at
}

// Turbo's two shit hot breaks: a wide circuit overhead at 1,900 ft, then the
// break at the ship. The abeam is the second pattern's, not the circuit's
// 4.7 and 4.3 nm.
func TestPatternBreakAtTheShip(t *testing.T) {
	for _, c := range []struct {
		name, track    string
		nm, ftLo, ftHi float64
	}{
		{"2026-12-23 22:25", "2605:-80:1982:0|2251:-137:1980:273|1894:-178:1979:274|1536:-204:1979:274|1178:-225:1980:274|820:-245:1981:274|459:-255:1980:275|95:-255:1980:274|-265:-251:1981:274|-623:-248:1981:274|-986:-234:1979:275|-1351:-190:1972:274|-1704:-111:1967:275|-2047:3:1963:277|-2379:152:1962:278|-2696:332:1962:279|-2997:546:1962:281|-3277:789:1962:283|-3535:1060:1962:285|-3768:1357:1962:288|-3973:1677:1962:290|-4149:2018:1962:293|-4294:2379:1962:295|-4406:2754:1962:298|-4486:3153:1962:301|-4528:3550:1962:303|-4533:3964:1962:307|-4502:4368:1962:309|-4434:4772:1962:312|-4331:5173:1962:314|-4191:5565:1962:318|-4017:5948:1963:319|-3810:6316:1963:323|-3565:6676:1963:324|-3294:7008:1963:327|-2994:7319:1963:329|-2669:7604:1963:331|-2319:7863:1963:331|-1946:8093:1963:333|-1555:8293:1963:336|-1145:8461:1963:336|-723:8595:1963:337|-279:8697:1963:337|158:8759:1962:337|611:8792:1931:339|1054:8795:1860:338|1496:8768:1749:338|1934:8711:1609:336|2363:8623:1452:335|2784:8502:1286:334|3193:8348:1115:332|3585:8162:950:332|3957:7943:812:330|4307:7691:723:327|4625:7410:701:324|4915:7104:714:322|5178:6777:730:321|5415:6419:757:317|5613:6055:784:316|5781:5681:785:314|5919:5296:773:311|6023:4904:756:308|6089:4508:756:306|6118:4114:760:302|6112:3721:763:299|6071:3333:765:297|5996:2955:766:294|5887:2587:767:292|5746:2235:767:289|5574:1900:767:287|5372:1585:767:285|5143:1292:767:283|4890:1025:767:281|4603:777:767:280|4303:566:767:278|3988:387:767:277|3657:240:767:276|3314:125:767:275|2962:44:769:275|2606:-11:772:275|2248:-43:775:275|1880:-60:781:281|1486:-71:787:301|1065:-81:790:319|640:-66:791:325|263:88:797:309|-14:366:801:298|-156:719:807:291|-166:1095:787:287|-45:1455:754:283|181:1741:728:278|488:1936:715:270|815:2015:705:257|1137:1994:693:240|1410:1899:677:220|1644:1757:657:209|1844:1575:631:206|2005:1360:604:205|2123:1119:580:204|2190:868:558:198|2208:625:534:185|2180:406:517:168|2114:216:497:153|2014:55:464:144|1869:-79:428:146|1708:-170:412:142|1542:-220:391:132|1374:-228:353:128|1213:-205:309:124|1058:-177:277:121|905:-151:244:119|748:-125:217:121|592:-101:190:120|437:-79:164:120|282:-56:139:120|128:-32:112:119|-28:-5:85:121|-173:21:72:111", 0.82, 720, 760},
		{"2026-12-24 07:05", "1834:-174:1882:0|1492:-201:1896:261|1149:-227:1907:262|805:-246:1912:262|461:-251:1914:262|118:-251:1915:262|-226:-244:1916:262|-569:-233:1916:262|-912:-211:1914:261|-1254:-162:1907:263|-1588:-77:1901:263|-1912:43:1897:264|-2225:198:1896:266|-2521:384:1896:267|-2805:608:1896:269|-3061:855:1896:271|-3305:1144:1896:274|-3508:1445:1896:276|-3683:1767:1896:278|-3826:2106:1896:281|-3937:2461:1896:284|-4014:2830:1896:287|-4058:3218:1896:290|-4064:3602:1896:293|-4034:3988:1896:295|-3968:4373:1896:298|-3866:4755:1896:301|-3728:5130:1896:305|-3556:5494:1896:307|-3350:5846:1896:309|-3112:6179:1896:312|-2845:6493:1896:315|-2548:6784:1896:316|-2225:7051:1896:318|-1880:7289:1896:320|-1513:7499:1896:323|-1128:7676:1896:322|-728:7821:1896:324|-316:7932:1896:325|107:8008:1896:326|539:8049:1896:325|989:8053:1884:326|1416:8028:1834:326|1840:7973:1752:325|2258:7886:1655:325|2663:7764:1559:323|3055:7608:1471:321|3430:7418:1389:320|3784:7198:1308:319|4117:6950:1224:316|4426:6675:1134:314|4707:6378:1041:312|4960:6059:948:309|5178:5722:869:306|5358:5367:822:303|5500:5001:788:300|5607:4624:762:297|5679:4240:728:294|5710:3851:714:291|5699:3473:724:288|5653:3101:733:285|5572:2738:736:282|5456:2391:750:280|5307:2059:767:277|5130:1745:756:275|4913:1434:740:272|4678:1168:737:270|4419:931:738:268|4139:723:740:267|3840:545:742:265|3530:390:749:265|3212:253:753:264|2886:136:755:263|2554:44:753:263|2215:-18:749:263|1860:-48:752:271|1479:-59:759:289|1075:-66:764:308|654:-65:764:322|252:19:749:314|-95:229:745:302|-337:529:743:293|-457:888:739:288|-451:1260:726:284|-331:1608:709:280|-119:1900:695:276|159:2117:688:270|474:2251:687:261|799:2304:689:250|1110:2287:681:237|1424:2212:659:234|1702:2090:643:231|1951:1930:630:219|2153:1748:627:207|2309:1551:624:191|2423:1341:612:182|2496:1122:594:177|2530:904:576:168|2536:700:552:156|2514:504:520:151|2457:315:480:151|2363:135:453:154|2233:-22:444:155|2084:-143:444:146|1927:-228:441:136|1754:-278:427:137|1575:-286:407:137|1404:-263:381:131|1246:-231:355:123|1089:-200:327:122|929:-171:296:121|770:-143:260:123|609:-114:224:124|450:-85:187:124|282:-56:150:125|117:-29:115:126|-44:-3:83:125|-181:20:72:106", 1.08, 685, 710},
	} {
		tr := NewTracker(NimitzParams())
		p := tr.pattern("Raider 306", historyFrom(tr, "Raider 306", c.track))
		if !p.HasAbeam || math.Abs(p.AbeamNm-c.nm) > 0.05 || p.AbeamFt < c.ftLo || p.AbeamFt > c.ftHi {
			t.Errorf("%s: abeam %.2f nm %.0f ft", c.name, p.AbeamNm, p.AbeamFt)
		}
	}
}
