package doomruntime

import (
	"reflect"
	"testing"

	"gddoom/internal/demo"
	"gddoom/internal/doomrand"
	"gddoom/internal/mapdata"
)

func TestBoomRebirthResetsPhaseBeforeSpawningWithoutReseeding(t *testing.T) {
	old := doomrand.Capture()
	defer doomrand.Restore(old)
	settings := demo.GameOptions{Seed: 1993, Insurance: true, MonstersRemember: true, PlayerBobbing: true}
	m := &mapdata.Map{Name: "MAP01", Things: []mapdata.Thing{{Type: 1}, {Type: 66, X: 128}}, Sectors: []mapdata.Sector{{CeilingHeight: 128}}}
	opts := Options{Headless: true, BoomGameOptions: &settings}
	g := newGame(cloneMapForRestart(m), opts)
	for i := 0; i < 37; i++ {
		doomrand.PRandom(doomrand.Tracer)
		doomrand.AdvanceLogicTic()
	}
	before := doomrand.Capture()
	// The reference resets boom_basetic before P_SetupLevel's spawn draws.
	doomrand.SetLogicTic(0)
	expected := newGameWithRNG(cloneMapForRestart(m), opts, false)
	want := doomrand.Capture()
	doomrand.Restore(before)
	g.demoTick = 77
	g.worldTic = 37
	g.demoPaused = true
	g.playerReborn = true
	g.isDead = true
	g.stats.Health = 0
	g.inventory.Weapons[2001] = true
	g.inventory.Backpack = true
	g.inventory.CardKeys[0] = true
	g.respawnDemoPlayer()
	if got := doomrand.Capture(); got != want || got.LogicTic != 0 || got.Seeds[doomrand.Tracer] != before.Seeds[doomrand.Tracer] {
		t.Fatal("rebirth reseeded random streams or spawned actors before resetting the phase")
	}
	if !reflect.DeepEqual(g.thingStateTics, expected.thingStateTics) || !reflect.DeepEqual(g.thingLastLook, expected.thingLastLook) {
		t.Fatal("actor spawn state differs from a reload using phase zero")
	}
	if g.demoTick != 77 || g.worldTic != 0 || g.demoPaused || g.playerReborn || g.isDead || g.stats.Health != 100 || g.inventory.Backpack || g.inventory.CardKeys[0] || g.inventory.Weapons[2001] {
		t.Fatal("rebirth lost the command cursor or retained the previous level/player state")
	}
}

func TestBoomRecordedPauseAdvancesPhaseWithoutWorldOrGameplayDraws(t *testing.T) {
	old := doomrand.Capture()
	defer doomrand.Restore(old)
	for _, trace := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "trace"}[trace], func(t *testing.T) {
			settings := demo.GameOptions{Seed: 1993, Insurance: true, PlayerBobbing: true}
			script := &DemoScript{Header: DemoHeader{Version: 202, Skill: 2, Episode: 1, Map: 1, PlayerInGame: [4]bool{true}, BoomOptions: settings.Bytes()}, Tics: []DemoTic{{Buttons: 129}, {}, {Buttons: 129}, {}}}
			opts := Options{Headless: true, DemoScript: script}
			if trace {
				opts.DemoTracePath = t.TempDir() + "/pause.jsonl"
			}
			g := newGame(&mapdata.Map{Name: "MAP01", Things: []mapdata.Thing{{Type: 1}}, Sectors: []mapdata.Sector{{CeilingHeight: 128}}}, opts)
			before := doomrand.Capture()
			for i := 0; i < 2; i++ {
				if err := g.advanceDemoTic(); err != nil {
					t.Fatal(err)
				}
				after := doomrand.Capture()
				if after.LogicTic != uint32(i+1) || g.worldTic != 0 || after.PlayIndex != before.PlayIndex {
					t.Fatal("pause stopped the Boom clock or advanced the world/RNG")
				}
				for cls, seed := range before.Seeds {
					if cls != int(doomrand.Misc) && after.Seeds[cls] != seed {
						t.Fatal("pause drew gameplay RNG")
					}
				}
			}
			for i := 0; i < 2; i++ {
				if err := g.advanceDemoTic(); err != nil {
					t.Fatal(err)
				}
			}
			if g.worldTic != 2 || doomrand.LogicTic() != 4 {
				t.Fatal("resuming the world lost recorded pause time")
			}
		})
	}
}

func TestVanillaReloadKeepsExistingClock(t *testing.T) {
	old := doomrand.Capture()
	defer doomrand.Restore(old)
	doomrand.Clear()
	doomrand.SetLogicTic(37)
	newGameWithRNG(&mapdata.Map{Name: "MAP01", Things: []mapdata.Thing{{Type: 1}}, Sectors: []mapdata.Sector{{CeilingHeight: 128}}}, Options{Headless: true}, false)
	if doomrand.LogicTic() != 37 {
		t.Fatal("Boom basetic reset leaked into vanilla reload")
	}
}

func TestBoomSlidingCorpseIgnoresActorsButResurrectionRestoresBlocking(t *testing.T) {
	g := newArchvileRaiseTestGame(48, 0)
	g.m.Things = append(g.m.Things, mapdata.Thing{Type: 3002, X: 80, Flags: 7})
	g.thingHP = append(g.thingHP, 150)
	g.thingCollected = append(g.thingCollected, false)
	g.thingAggro = append(g.thingAggro, false)
	g.ensureMonsterAIState()
	for _, boom := range []bool{false, true} {
		g.boomMomentumDropoff = boom
		_, _, _, ok := g.tryMoveProbeMonsterWithDropoff(1, 9, 49*fracUnit, 0, true)
		if ok != boom {
			t.Fatalf("Boom=%v corpse movement accepted=%v", boom, ok)
		}
	}
	g.thingStatePhase[1] = 1 // Still solid, before A_Fall.
	if _, _, _, ok := g.tryMoveProbeMonsterWithDropoff(1, 9, 49*fracUnit, 0, true); ok {
		t.Fatal("solid death frame passed through a monster")
	}
	g.thingStatePhase[1] = 4
	if g.archvileTryRaiseCorpse(0) {
		t.Fatal("resurrection ignored the restored body's collision flags")
	}
}
