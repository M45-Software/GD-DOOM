package doomruntime

import "gddoom/internal/demo"

// This is a view of the local weapon only. It advances the existing psprite
// definitions without running combat actions or writing to the replicated player.
type authorityWeaponPresentation struct {
	state, flash    weaponPspriteState
	tics, flashTics int
	ammo            int
	attackDown      bool
}

type authorityPredictedWeaponSound struct {
	tic  uint32
	kind soundEvent
}

func (p *ClientPrediction) updateWeaponPresentation(playTic uint32) {
	g := p.g
	p.weaponPresentation = authorityWeaponPresentation{}
	weapon, ok := weaponDefs[g.inventory.ReadyWeapon]
	if !ok || weapon.ammo == ammoKindNone || g.isDead || g.inventory.PendingWeapon != 0 || len(p.history) == 0 {
		return
	}
	w := authorityWeaponPresentation{
		state: g.weaponState, flash: g.weaponFlashState,
		tics: g.weaponStateTics, flashTics: g.weaponFlashTics,
		ammo: weaponAmmoCount(g.stats, weapon.ammo), attackDown: g.weaponAttackDown,
	}
	tic := p.authoritativeTic
	for _, input := range p.history {
		// The server clears fire intent on a missing command. Run the same
		// neutral gaps as player prediction.
		for tic+1 < input.Tick {
			tic++
			if !w.step(weapon, false, nil) {
				return
			}
		}
		tic = input.Tick
		if demoButtonWeaponSlot(input.Command.Buttons) != 0 {
			return // wait for the confirmed weapon switch
		}
		var play func(soundEvent)
		if tic == playTic {
			play = func(kind soundEvent) { p.playPredictedWeaponSound(tic, kind) }
		}
		if !w.step(weapon, input.Command.Buttons&demo.ButtonAttack != 0, play) {
			return
		}
	}
	p.weaponPresentation = w
}

// step returns false when feedback needs a new authoritative weapon state, such
// as raising a different weapon or automatically switching when ammo runs out.
func (w *authorityWeaponPresentation) step(weapon weaponDef, attack bool, play func(soundEvent)) bool {
	if w.state == weaponStateNone || w.state == weapon.upstate || w.state == weapon.downstate {
		return false
	}
	if w.tics > 0 {
		w.tics--
	}
	if w.tics == 0 && !w.enter(weapon, weaponPspriteDefs[w.state].next, attack, play) {
		return false
	}
	// P_MovePsprites advances the flash after the weapon, including when the
	// weapon just started a flash on this tic.
	if w.flash != weaponStateNone && w.flashTics > 0 {
		w.flashTics--
		if w.flashTics == 0 {
			w.startFlash(weaponPspriteDefs[w.flash].next)
		}
	}
	return true
}

func (w *authorityWeaponPresentation) enter(weapon weaponDef, state weaponPspriteState, attack bool, play func(soundEvent)) bool {
	for state != weaponStateNone {
		def, ok := weaponPspriteDefs[state]
		if !ok {
			return false
		}
		w.state, w.tics = state, def.tics
		switch def.action {
		case weaponPspriteActionReady:
			if !attack {
				w.attackDown = false
			} else if !w.attackDown || !weapon.nonAutoRefire {
				if w.ammo < weapon.minAmmo {
					return false
				}
				w.attackDown, state = true, weapon.atkstate
				continue
			}
		case weaponPspriteActionCloseShotgun2, weaponPspriteActionReFire:
			if def.action == weaponPspriteActionCloseShotgun2 && play != nil {
				play(soundEventShotgunClose)
			}
			if w.ammo < weapon.minAmmo {
				return false
			}
			if attack {
				w.attackDown, state = true, weapon.atkstate
				continue
			}
		case weaponPspriteActionCheckReload:
			if w.ammo < weapon.minAmmo {
				return false
			}
		case weaponPspriteActionRaise, weaponPspriteActionLower:
			return false
		default:
			w.applyEffect(weapon, def.action, play)
		}
		if w.tics != 0 {
			return true
		}
		state = def.next
	}
	return false
}

func (w *authorityWeaponPresentation) startFlash(state weaponPspriteState) {
	w.flash, w.flashTics = state, weaponPspriteDefs[state].tics
}

func (w *authorityWeaponPresentation) applyEffect(weapon weaponDef, action weaponPspriteAction, play func(soundEvent)) {
	sound := soundEvent(-1)
	switch action {
	case weaponPspriteActionFirePistol:
		w.ammo--
		w.startFlash(weapon.flashstate)
		sound = soundEventShootPistol
	case weaponPspriteActionFireShotgun:
		w.ammo--
		w.startFlash(weapon.flashstate)
		sound = soundEventShootShotgun
	case weaponPspriteActionFireSuperShotgun:
		w.ammo -= 2
		w.startFlash(weapon.flashstate)
		sound = soundEventShootSuperShotgun
	case weaponPspriteActionFireChaingun:
		sound = soundEventShootPistol
		if w.ammo > 0 {
			w.ammo--
			flash := weaponStateChaingunFlash1
			if w.state == weaponStateChaingunAtk2 {
				flash = weaponStateChaingunFlash2
			}
			w.startFlash(flash)
		}
	case weaponPspriteActionGunFlash:
		w.startFlash(weapon.flashstate)
	case weaponPspriteActionFireMissile:
		w.ammo--
		sound = soundEventShootRocket
	case weaponPspriteActionFirePlasma:
		w.ammo--
		// Plasma's alternate flash is cosmetic. Never sample gameplay RNG.
		w.startFlash(weapon.flashstate)
		sound = soundEventShootPlasma
	case weaponPspriteActionBFGSound:
		sound = soundEventShootBFG
	case weaponPspriteActionFireBFG:
		w.ammo -= weapon.minAmmo
		w.startFlash(weapon.flashstate)
	case weaponPspriteActionOpenShotgun2:
		sound = soundEventShotgunOpen
	case weaponPspriteActionLoadShotgun2:
		sound = soundEventShotgunLoad
	default:
		return
	}
	if sound >= 0 && play != nil {
		play(sound)
	}
}

func (p *ClientPrediction) playPredictedWeaponSound(tic uint32, kind soundEvent) {
	g := p.g
	if g.snd == nil {
		return
	}
	sound := authorityPredictedWeaponSound{tic, kind}
	for _, played := range p.predictedWeaponSounds {
		if played == sound {
			return
		}
	}
	p.predictedWeaponSounds = append(p.predictedWeaponSounds, sound)
	g.playAuthoritySound(authoritySoundEvent{ID: uint64(tic), Tick: tic, Kind: kind, LocalPlayer: p.viewer}, p.epoch, p.viewer)
}

func (p *ClientPrediction) alreadyPlayedWeaponSound(event authoritySoundEvent) bool {
	if event.LocalPlayer != p.viewer {
		return false
	}
	for _, sound := range p.predictedWeaponSounds {
		// Player thinking records the sound before beginWorldTic advances
		// the world to the command's finalized tick.
		if sound.tic-1 == event.Tick && sound.kind == event.Kind {
			return true
		}
	}
	return false
}

func (g *game) displayedWeaponStates() (weaponPspriteState, weaponPspriteState) {
	if p := g.clientPrediction; p != nil && p.weaponPresentation.state != weaponStateNone {
		return p.weaponPresentation.state, p.weaponPresentation.flash
	}
	return g.weaponState, g.weaponFlashState
}
