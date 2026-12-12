package placement

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand"
	"slices"
	"testing"
)

// goldenPlans are the plans of the engine of step 7, before the criteria, on
// the clusters of goldenCases: the default criteria must give them again,
// move for move. Changed on purpose on the 4th of November 2026, after the
// review of the engine: the leaders of a rebalance reach their tolerance, those
// below the mean raised too, where step 7 only made those above it hand over.
// The orders of 35 of the 43 rebalances changed, no partition its replicas; on
// 3,000 topologies drawn, 1,961 plans changed, none in its data, and the
// leaders within 10 % went from 694 to 1,407. Changed on purpose again on the
// 5th of November 2026: a relocation of whole brokers weighs the rule without
// them, as a drain does; 12 of the 30 tangled relocations changed.
var goldenPlans = map[string]string{
	"bank/drain/0":               "b5215254860e6248",
	"bank/drain/1":               "3cb0c183e08ec118",
	"bank/drain/2":               "ce97da3cecb6570f",
	"bank/drain/3":               "17844bc367450be2",
	"bank/drain/4":               "a3a3c5225832bbae",
	"bank/drain/5":               "0dea3d68d11ed4be",
	"bank/drain/6":               "a3a3c5225832bbae",
	"bank/drain/7":               "515a3b6d215669f4",
	"bank/rebalance/0":           "b80d6fa6cc5bc91d",
	"bank/rebalance/1":           "88fb6964344977bd",
	"bank/rebalance/2":           "07be706cbd44ca7f",
	"bank/rebalance/3":           "de6972d67c2dcbe4",
	"bank/rebalance/4":           "0f29092b7512dba4",
	"bank/rebalance/5":           "3a5a840b6cec0baf",
	"bank/rebalance/6":           "c22cdac46f0c3d49",
	"bank/rebalance/7":           "80c9896dcd6e2d87",
	"bank/relocate/0":            "6e746265d59e1867",
	"bank/relocate/1":            "faa47f6db1f0d059",
	"bank/relocate/2":            "bbe5cf47646638d6",
	"bank/relocate/3":            "6f3c051c4c0af4df",
	"bank/relocate/4":            "462291f1388bd335",
	"bank/relocate/5":            "c8836e31fabc84c0",
	"bank/relocate/6":            "848b6f5814a4e4d4",
	"bank/relocate/7":            "e1377ba9ca144f38",
	"bank/resize/0":              "7e90b47d398f7a27",
	"bank/resize/1":              "615049feb6cbdd7f",
	"bank/resize/2":              "764d3f305ff49fde",
	"bank/resize/3":              "e4766d5cbe8ba5e4",
	"bank/resize/4":              "39b34ac078e9279d",
	"bank/resize/5":              "8bd28d3599dd0260",
	"bank/resize/6":              "ea9872a16d51aa93",
	"bank/resize/7":              "61f6317f041edbd3",
	"preset/drain/demo":          "0847cd0a9c621b63",
	"preset/drain/showcase2":     "d7795a2dfe6c2f7e",
	"preset/drain/showcase3":     "82b5f0321bf48988",
	"preset/drain/showcase5":     "2175969923ba5026",
	"preset/drain/small":         "0847cd0a9c621b63",
	"preset/rebalance/demo":      "5ec18be6a2ebf7e6",
	"preset/rebalance/showcase2": "6817d7207f678ebc",
	"preset/rebalance/showcase3": "436ce40872b8cd32",
	"preset/rebalance/showcase5": "799a27417d08e643",
	"preset/rebalance/small":     "5ec18be6a2ebf7e6",
	"tangled/drain/0":            "59cace9aac12f6b0",
	"tangled/drain/1":            "ab64c16429dbaa88",
	"tangled/drain/10":           "b342c426e114cde0",
	"tangled/drain/11":           "1d4792af0f63eda6",
	"tangled/drain/12":           "ab51042a5b474cd4",
	"tangled/drain/13":           "82ed62a5e661f573",
	"tangled/drain/14":           "f19fe94fed9f4c83",
	"tangled/drain/15":           "c6f9539a199296d8",
	"tangled/drain/16":           "f01266437a1238a6",
	"tangled/drain/17":           "ad4cbcb8a88491a2",
	"tangled/drain/18":           "7a6900dacb31a434",
	"tangled/drain/19":           "9dca72655dfad042",
	"tangled/drain/2":            "ba7ba21f48acb9f7",
	"tangled/drain/20":           "7af0d97d542878de",
	"tangled/drain/21":           "04c03082695d4ed8",
	"tangled/drain/22":           "ff9d5e5a1db748e7",
	"tangled/drain/23":           "46055b3cc22bc73b",
	"tangled/drain/24":           "ce9367593346581d",
	"tangled/drain/25":           "b6d783adf1cdaeef",
	"tangled/drain/26":           "568ef9c9ddf530f6",
	"tangled/drain/27":           "d71eea2d502f2ec3",
	"tangled/drain/28":           "bc6d948e08b59ed1",
	"tangled/drain/29":           "896ac0b715311173",
	"tangled/drain/3":            "79148e30ad5bca51",
	"tangled/drain/4":            "9e2f2ceb9ed499d1",
	"tangled/drain/5":            "9b80ccca4c4bdf84",
	"tangled/drain/6":            "956e55687fa60cc6",
	"tangled/drain/7":            "3ff20a184a425f5d",
	"tangled/drain/8":            "ce615f42edb5e25e",
	"tangled/drain/9":            "ae7c8624f276722c",
	"tangled/rebalance/0":        "2358bb04fb9b488a",
	"tangled/rebalance/1":        "e71044b2758046f4",
	"tangled/rebalance/10":       "47c6a899e9f5183e",
	"tangled/rebalance/11":       "9fdfe40a741c8492",
	"tangled/rebalance/12":       "1fe5218246d6927a",
	"tangled/rebalance/13":       "8d5e3b2592c5e364",
	"tangled/rebalance/14":       "4f5b7670684d3717",
	"tangled/rebalance/15":       "ace78a4b21005320",
	"tangled/rebalance/16":       "46f1e0b6c2f18a9c",
	"tangled/rebalance/17":       "c403b0331eca0ce8",
	"tangled/rebalance/18":       "a694268cac775791",
	"tangled/rebalance/19":       "2bb8a4fa790d4ae6",
	"tangled/rebalance/2":        "c34e1223ac605a03",
	"tangled/rebalance/20":       "49a6c87c11ddd36a",
	"tangled/rebalance/21":       "add12b9b4ebe2c6d",
	"tangled/rebalance/22":       "e4a47261749e46f2",
	"tangled/rebalance/23":       "32f524e8118dec06",
	"tangled/rebalance/24":       "237f416bce2b77a3",
	"tangled/rebalance/25":       "b44d69182eb4704f",
	"tangled/rebalance/26":       "0afaac92851bdd9f",
	"tangled/rebalance/27":       "ab1de1c1099818b8",
	"tangled/rebalance/28":       "1ad4fd9b377281c5",
	"tangled/rebalance/29":       "3a967e9a49a18743",
	"tangled/rebalance/3":        "6bc905d5ae1690f5",
	"tangled/rebalance/4":        "77f761894a355a01",
	"tangled/rebalance/5":        "0bc49079cb2761a0",
	"tangled/rebalance/6":        "34fbd25677202618",
	"tangled/rebalance/7":        "3c9099fe9f52df79",
	"tangled/rebalance/8":        "f2d7ad6bf3ca31ac",
	"tangled/rebalance/9":        "09b3d81393534d59",
	"tangled/relocate/0":         "8d5179cdb928e8d1",
	"tangled/relocate/1":         "b6fbd4cb25ee6696",
	"tangled/relocate/10":        "7ae9203f7fa4c2a5",
	"tangled/relocate/11":        "c6d8d0507258544d",
	"tangled/relocate/12":        "14347b20338175e7",
	"tangled/relocate/13":        "27f43c0b7fdad8fa",
	"tangled/relocate/14":        "d50eb8c57be0c853",
	"tangled/relocate/15":        "e3c39247eab25dd7",
	"tangled/relocate/16":        "c282f088f5c538f3",
	"tangled/relocate/17":        "c8a00d41330fa367",
	"tangled/relocate/18":        "a3a3c5225832bbae",
	"tangled/relocate/19":        "ccf676367b1246d3",
	"tangled/relocate/2":         "6b21aec39a7faa81",
	"tangled/relocate/20":        "a3a3c5225832bbae",
	"tangled/relocate/21":        "f09e2639302ef613",
	"tangled/relocate/22":        "dd8de90d34fdc396",
	"tangled/relocate/23":        "d15863ef1768b3d8",
	"tangled/relocate/24":        "3098538db5f6954c",
	"tangled/relocate/25":        "94d2bcd93972e538",
	"tangled/relocate/26":        "cb9c486e5d01c203",
	"tangled/relocate/27":        "03779a7f9b11ffb5",
	"tangled/relocate/28":        "6e57359b18122e8a",
	"tangled/relocate/29":        "75ffec0580743d16",
	"tangled/relocate/3":         "d4218326e613a993",
	"tangled/relocate/4":         "a3a3c5225832bbae",
	"tangled/relocate/5":         "25ef2c2c51c525b8",
	"tangled/relocate/6":         "956e55687fa60cc6",
	"tangled/relocate/7":         "537409db304dfc5d",
	"tangled/relocate/8":         "771f07a6a4d55fd3",
	"tangled/relocate/9":         "8259905711389d5c",
	"tangled/resize/0":           "c21b9de5348dd047",
	"tangled/resize/1":           "bf1de8bdd7573bb6",
	"tangled/resize/10":          "ee08e756897782d7",
	"tangled/resize/11":          "3c1a2a5a706183dd",
	"tangled/resize/12":          "12bdc024e4bf7017",
	"tangled/resize/13":          "fe31945f48ec2944",
	"tangled/resize/14":          "57a03d4290b428c7",
	"tangled/resize/15":          "bade5ba1a0ecc243",
	"tangled/resize/16":          "5c053718c83093bd",
	"tangled/resize/17":          "6cdc552dca4fc71d",
	"tangled/resize/18":          "ce4d3a4e6b4eda75",
	"tangled/resize/19":          "ac083edaefc7954e",
	"tangled/resize/2":           "77d49a7f69bfba32",
	"tangled/resize/20":          "1a6e3a73c9290f76",
	"tangled/resize/21":          "cf6bb104d093078e",
	"tangled/resize/22":          "6f45ed91608b842e",
	"tangled/resize/23":          "9b8e3d282e075210",
	"tangled/resize/24":          "0d4a64060103e917",
	"tangled/resize/25":          "c9c05c0c490ff084",
	"tangled/resize/26":          "39616ede51c29368",
	"tangled/resize/27":          "0117a85042d46108",
	"tangled/resize/28":          "a14937dd2649e9f3",
	"tangled/resize/29":          "1cb28093f5818696",
	"tangled/resize/3":           "cc6aafb8dc6c8d3a",
	"tangled/resize/4":           "d9cb9d7513fdf918",
	"tangled/resize/5":           "ed69059a3fab9e5a",
	"tangled/resize/6":           "e6e5cd92ea76d58f",
	"tangled/resize/7":           "9533c2a383bfbd93",
	"tangled/resize/8":           "1f731334e200f5ed",
	"tangled/resize/9":           "3b673cfa6bc978fd",
}

// goldenCases computes a few plans of every kind on clusters drawn from fixed
// seeds, a bench, tangled topologies and the presets of the simulator, each
// summed up as a hash of its moves and refusals.
func goldenCases(t *testing.T, by ...Criterion) map[string]string {
	t.Helper()
	sum := func(moves []Move, refused []Refusal) string {
		h := sha256.Sum256(fmt.Appendf(nil, "%v %v", moves, refused))
		return hex.EncodeToString(h[:8])
	}
	out := map[string]string{}
	all := func(Partition) bool { return true }
	for seed := range int64(8) {
		r := rand.New(rand.NewSource(seed))
		brokers := bank(1 + int(seed)%3)
		c := Cluster{Brokers: brokers, Partitions: random(r, brokers, 600, []float64{0.34, 1}[seed%2])}
		out[fmt.Sprint("bank/rebalance/", seed)] = sum(Rebalance(c, by...))
		out[fmt.Sprint("bank/drain/", seed)] = sum(Drain(c, brokers[int(seed)%len(brokers)].ID, by...))
		out[fmt.Sprint("bank/relocate/", seed)] = sum(Relocate(c, func(p Partition) bool { return p.ID%3 == 0 }, inRack(brokers, "dc1")[:2], inRack(brokers, "dc1")[2:], by...))
		out[fmt.Sprint("bank/resize/", seed)] = sum(Resize(c, func(p Partition) bool { return p.Topic == "t1" }, 4, by...))
	}
	for seed := range int64(30) {
		r := rand.New(rand.NewSource(seed))
		brokers := tangled(r)
		alive := receiving(brokers)
		if len(alive) < 2 {
			continue
		}
		c := Cluster{Brokers: brokers, Partitions: randomPartitions(r, brokers, 40, 6)}
		out[fmt.Sprint("tangled/rebalance/", seed)] = sum(Rebalance(c, by...))
		out[fmt.Sprint("tangled/resize/", seed)] = sum(Resize(c, all, 1+r.Intn(min(6, len(alive))), by...))
		out[fmt.Sprint("tangled/drain/", seed)] = sum(Drain(c, alive[r.Intn(len(alive))].ID, by...))
		var from, to []int32
		for _, b := range brokers {
			switch r.Intn(4) {
			case 0:
				from = append(from, b.ID)
			case 1, 2:
				to = append(to, b.ID)
			}
		}
		out[fmt.Sprint("tangled/relocate/", seed)] = sum(Relocate(c, all, from, to, by...))
	}
	for _, preset := range []string{"small", "demo", "showcase2", "showcase3", "showcase5"} {
		c := fromSim(t, preset)
		for i := range c.Partitions {
			p := &c.Partitions[i]
			p.Size = int64(len(p.Topic)*7919+int(p.ID)*104729) % (1 << 24)
		}
		out["preset/rebalance/"+preset] = sum(Rebalance(c, by...))
		id := c.Brokers[0].ID
		out["preset/drain/"+preset] = sum(Drain(c, id, by...))
	}
	return out
}

// The default criteria give the plans of step 7 again, move for move, said
// or left out.
func TestDefaultCriteriaGiveTheSamePlans(t *testing.T) {
	for name, got := range map[string]map[string]string{"left out": goldenCases(t), "said": goldenCases(t, DefaultCriteria...)} {
		keys := slices.Sorted(func(yield func(string) bool) {
			for k := range got {
				if !yield(k) {
					return
				}
			}
		})
		for _, k := range keys {
			if want, ok := goldenPlans[k]; !ok || want != got[k] {
				t.Errorf("%s: %s: %s, want %s", name, k, got[k], want)
			}
		}
		if len(got) != len(goldenPlans) {
			t.Errorf("%s: %d plans, %d golden", name, len(got), len(goldenPlans))
		}
	}
}
