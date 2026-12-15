package doomruntime

import (
	"slices"
	"testing"

	"gddoom/internal/demo"
	"gddoom/internal/doomrand"
	"gddoom/internal/netgame"
)

func prepareAuthorityWeaponPresentation(t *testing.T, id weaponID) (*Authority, *ClientPrediction) {
	t.Helper()
	a, prediction := predictionTestWorld(t)
	player := a.players[1]
	player.inventory.ReadyWeapon = id
	player.weaponState = weaponInfo(id).readystate
	player.weaponStateTics = 1
	player.weaponPSpriteY = weaponTopY
	player.stats.Bullets, player.stats.Shells, player.stats.Rockets, player.stats.Cells = 200, 50, 50, 300
	if _, err := prediction.Reconcile(predictionSnapshot(t, a, 2, netgame.InputAck{})); err != nil {
		t.Fatal(err)
	}
	prediction.g.clientPrediction = prediction
	return a, prediction
}

func TestAuthorityWeaponPresentationPredictsShotBeforeConfirmation(t *testing.T) {
	a, p := prepareAuthorityWeaponPresentation(t, weaponPistol)
	g := p.g
	played := captureAuthoritySoundBatch(g)
	g.opts.SpritePatchBank = map[string]WallTexture{"PISGA0": {}, "PISGB0": {}, "PISFA0": {}}
	menuRNG, playRNG := doomrand.State()
	ammo := g.stats.Bullets
	for tic := uint32(1); tic <= 5; tic++ {
		cmd := demo.Tic{}
		if tic == 1 {
			cmd.Buttons = demo.ButtonAttack
		}
		if err := p.Predict(netgame.Input{Sequence: tic, Tick: tic, Command: cmd}); err != nil {
			t.Fatal(err)
		}
		if tic < 5 && len(*played) != 0 {
			t.Fatalf("pistol skipped its windup at tic %d: %+v", tic, *played)
		}
	}
	menuAfter, playAfter := doomrand.State()
	if g.stats.Bullets != ammo || g.weaponState != weaponStatePistolReady || g.worldTic != 0 ||
		len(g.projectiles) != 0 || menuAfter != menuRNG || playAfter != playRNG {
		t.Fatal("weapon presentation mutated confirmed gameplay or RNG")
	}
	if g.weaponSpriteName() != "PISGB0" || g.weaponFlashSpriteName() != "PISFA0" ||
		len(*played) != 1 || (*played)[0].kind != soundEventShootPistol {
		t.Fatalf("shot feedback did not appear before confirmation: sprite=%q flash=%q sound=%+v",
			g.weaponSpriteName(), g.weaponFlashSpriteName(), *played)
	}
	for tic := uint32(1); tic <= 5; tic++ {
		cmd := demo.Tic{}
		if tic == 1 {
			cmd.Buttons = demo.ButtonAttack
		}
		if tic == 5 {
			// A spatial shot with the same sound and timestamp still plays.
			a.g.emitSoundEventAt(soundEventShootPistol, a.g.p.x, a.g.p.y)
		}
		if err := a.Step(map[byte]demo.Tic{1: cmd}); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Reconcile(predictionSnapshot(t, a, tic+2, netgame.InputAck{HasTick: true, Tick: tic, HasSequence: true, Sequence: tic})); err != nil {
			t.Fatal(err)
		}
	}
	if g.stats.Bullets != ammo-1 || len(*played) != 2 || len(p.predictedWeaponSounds) != 0 {
		t.Fatalf("confirmation lost ammo update or duplicated feedback: ammo=%d sounds=%+v pending=%+v", g.stats.Bullets, *played, p.predictedWeaponSounds)
	}
	if !(*played)[1].origin.positioned {
		t.Fatal("an unrelated spatial shot was suppressed")
	}
}

func TestAuthorityRangedWeaponPresentationFollowsServerFrames(t *testing.T) {
	for _, id := range []weaponID{weaponPistol, weaponShotgun, weaponSuperShotgun, weaponChaingun, weaponRocketLauncher, weaponPlasma, weaponBFG} {
		t.Run(weaponInfo(id).name, func(t *testing.T) {
			a, p := prepareAuthorityWeaponPresentation(t, id)
			captureAuthoritySoundBatch(p.g)
			for tic := uint32(1); tic <= 140; tic++ {
				cmd := demo.Tic{}
				if tic >= 2 && tic <= 105 {
					cmd.Buttons = demo.ButtonAttack
				}
				if err := p.Predict(netgame.Input{Sequence: tic, Tick: tic, Command: cmd}); err != nil {
					t.Fatal(err)
				}
				if err := a.Step(map[byte]demo.Tic{1: cmd}); err != nil {
					t.Fatal(err)
				}
				w, server := p.weaponPresentation, a.players[1]
				flashMatches := w.flash == server.weaponFlashState ||
					id == weaponPlasma && w.flash == weaponStatePlasmaFlash1 && server.weaponFlashState == weaponStatePlasmaFlash2
				if w.state != server.weaponState || w.tics != server.weaponStateTics ||
					!flashMatches || w.flashTics != server.weaponFlashTics ||
					w.ammo != weaponAmmoCount(server.stats, weaponInfo(id).ammo) {
					t.Fatalf("tic %d prediction=%+v server state=%d/%d flash=%d/%d",
						tic, w, server.weaponState, server.weaponStateTics, server.weaponFlashState, server.weaponFlashTics)
				}
			}
			events := a.g.authorityEvents
			var serverSounds []authorityPredictedWeaponSound
			for i := 0; i < events.count; i++ {
				event := events.events[(events.start+i)%len(events.events)]
				if event.LocalPlayer == 1 && event.Kind != soundEventPain {
					serverSounds = append(serverSounds, authorityPredictedWeaponSound{event.Tick + 1, event.Kind})
				}
			}
			if len(serverSounds) == 0 || !slices.Equal(p.predictedWeaponSounds, serverSounds) {
				t.Fatalf("predicted sounds=%+v want %+v", p.predictedWeaponSounds, serverSounds)
			}
		})
	}
}

func TestAuthorityWeaponPresentationWaitsForSwitchAndEmptyAmmo(t *testing.T) {
	for _, reason := range []string{"switch", "empty", "death"} {
		t.Run(reason, func(t *testing.T) {
			_, p := prepareAuthorityWeaponPresentation(t, weaponChaingun)
			played := captureAuthoritySoundBatch(p.g)
			cmd := demo.Tic{Buttons: demo.ButtonAttack}
			switch reason {
			case "switch":
				cmd.Buttons |= demoButtonChange
			case "empty":
				p.g.stats.Bullets = 0
			case "death":
				p.g.isDead = true
			}
			if err := p.Predict(netgame.Input{Sequence: 1, Tick: 1, Command: cmd}); err != nil {
				t.Fatal(err)
			}
			if p.weaponPresentation.state != weaponStateNone || len(*played) != 0 {
				t.Fatalf("predicted fire despite %s", reason)
			}
		})
	}
}

func TestAuthorityWeaponPresentationClearsRejectedShot(t *testing.T) {
	a, p := prepareAuthorityWeaponPresentation(t, weaponPistol)
	played := captureAuthoritySoundBatch(p.g)
	ammo := p.g.stats.Bullets
	for tic := uint32(1); tic <= 5; tic++ {
		var cmd demo.Tic
		if tic == 1 {
			cmd.Buttons = demo.ButtonAttack
		}
		if err := p.Predict(netgame.Input{Tick: tic, Sequence: tic, Command: cmd}); err != nil {
			t.Fatal(err)
		}
		// The client predicted the press, but its input packet never reached
		// the server before the tick's deadline.
		if err := a.Step(nil); err != nil {
			t.Fatal(err)
		}
	}
	if p.weaponPresentation.state != weaponStatePistolAtk2 || len(*played) != 1 {
		t.Fatal("fixture did not produce a local shot")
	}
	if _, err := p.Reconcile(predictionSnapshot(t, a, 3, netgame.InputAck{HasTick: true, Tick: 5})); err != nil {
		t.Fatal(err)
	}
	weapon, flash := p.g.displayedWeaponStates()
	if weapon != weaponStatePistolReady || flash != weaponStateNone || p.g.stats.Bullets != ammo ||
		len(*played) != 1 || len(p.predictedWeaponSounds) != 0 {
		t.Fatalf("rejected shot affected confirmed state: weapon=%d flash=%d ammo=%d playback=%+v", weapon, flash, p.g.stats.Bullets, *played)
	}
}
