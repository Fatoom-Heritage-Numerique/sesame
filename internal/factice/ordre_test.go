package factice_test

import (
	"context"
	"testing"
	"time"

	"github.com/Fatoom-Heritage-Numerique/sesame/internal/grappe"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/jcs"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/pin"
)

// Ordre des dépôts du PIN (décision 0082 ; API.md §1.5, §2.12) : un dépôt ne
// s'applique que si aucun autre ne l'a été depuis le tirage de son défi.

// vaut contrôle que le PIN évalue encore ev sur un nouvel appareil.
func (e *env) vaut(h *titulaire, x []byte, ev string) {
	e.t.Helper()
	if got := str(ok(e.t, e.open("c").evaluer(h, x)), "evaluation"); ev == "" || got != ev {
		e.t.Fatal("l'évaluation du dépôt le plus récent ne vaut plus")
	}
}

func TestDepotTardif(t *testing.T) {
	e := newEnv(t)
	h, c := enrolled(t, e, "u-ordre")
	x := element(t)
	ok(t, c.depot(h, "nouveau_pin", x))
	late := e.open("b") // demandes retenues par le réseau : défi tiré et signature faite avant le dépôt suivant
	d1, d2 := late.depotBody(h, h, "nouveau_pin", x, ""), late.depotBody(h, h, "redepot", x, "")
	ev := str(ok(t, c.depot(h, "nouveau_pin", x)), "evaluation")
	e.advance(time.Minute)
	line, rec := e.line(h.uid), func() pin.Record { r, _ := e.record(h.uid); return r }
	before := rec()
	expect(t, late.call("pin/deposer", d1), 409, "defi_invalide")
	expect(t, late.call("pin/deposer", d2), 409, "defi_invalide")
	if r := rec(); r.Depots != 2 || r.Left != before.Left || string(r.Key) != string(before.Key) || e.line(h.uid)["ecritLe"] != line["ecritLe"] {
		t.Fatalf("dépôt refusé qui change l'état : %+v", r)
	}
	e.vaut(h, x, ev)
	ev = str(ok(t, late.depot(h, "redepot", x)), "evaluation") // nouveau défi : admis
	e.vaut(h, x, ev)
	// ouverture garde la clé : elle ne suit pas ce rang.
	ok(t, late.evaluer(h, x))
	o := late.depotBody(h, h, "ouverture", x, "")
	ev = str(ok(t, c.depot(h, "redepot", x)), "evaluation")
	ok(t, late.call("pin/deposer", o))
	e.vaut(h, x, ev)
}

func TestPremiersDepotsConcurrents(t *testing.T) {
	e := newEnv(t)
	h, c := enrolled(t, e, "u-deux")
	x := element(t)
	other := e.open("b")
	d := other.depotBody(h, h, "nouveau_pin", x, "")
	ev := str(ok(t, c.depot(h, "nouveau_pin", x)), "evaluation")
	expect(t, other.call("pin/deposer", d), 409, "defi_invalide")
	e.vaut(h, x, ev)
	// Ensemble chez le leader : un seul est appliqué.
	r, _ := e.record(h.uid)
	out := make(chan jcs.Object, 2)
	for _, b := range []jcs.Object{c.depotBody(h, h, "nouveau_pin", x, ""), other.depotBody(h, h, "nouveau_pin", x, "")} {
		go func() {
			for _, in := range e.f.Server.Instances {
				if in.Grappe().Leader() {
					out <- in.Relay(context.Background(), jcs.Object{"route": "pin/deposer", "corps": b, "rang": float64(r.Depots)})
					return
				}
			}
			out <- nil
		}()
	}
	won := ""
	for range 2 {
		if o := <-out; o["statut"] == 200 {
			if won != "" {
				t.Fatal("deux dépôts de même rang appliqués")
			}
			won = str(sub(o, "corps"), "evaluation")
		} else if o["erreur"] != "defi_invalide" {
			t.Fatalf("second dépôt : %v", o)
		}
	}
	e.vaut(h, x, won)
}

func TestRelaisSansRang(t *testing.T) { // ARCHITECTURE.md §9.3
	e := newEnv(t)
	h, c := enrolled(t, e, "u-sans")
	b := c.depotBody(h, h, "nouveau_pin", element(t), "")
	for _, in := range e.f.Server.Instances {
		if in.Grappe().Leader() {
			if r := in.Relay(context.Background(), jcs.Object{"route": "pin/deposer", "corps": b}); r["erreur"] != "message_refuse" {
				t.Fatalf("relais sans rang : %v", r)
			}
		}
	}
}

// TestDepotEnAttente : un changement de grappe attend sa ligne (décision
// 0081) ; son rang reste celui de son défi.
func TestDepotEnAttente(t *testing.T) {
	for name, recopied := range map[string]bool{"recopié": true, "non recopié": false} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			h, c := enrolled(t, e, "u-attend")
			x := element(t)
			l := e.line(h.uid)
			l["grappePin"] = jcs.Object{"grappeId": "autre", "depuisLe": stampOf(e.now().Add(-31 * 24 * time.Hour))}
			e.put("titulaires/"+h.uid, l) // écrite à l'instant : le dépôt attend
			other, ev, slept := e.open("b"), "", false
			e.f.Clock.OnSleep = func() {
				if slept {
					return
				}
				if slept = true; recopied { // un autre dépôt entier passe pendant l'attente
					ev = str(ok(t, other.depot(h, "nouveau_pin", x)), "evaluation")
					return
				}
				key, _ := pin.NewKey(make([]byte, 32)) // un autre dépôt est appliqué, sa recopie échoue
				if code, _, err := e.g(e.leader()).Propose(context.Background(), pin.Op{UID: h.uid, Motif: "nouveau_pin", Key: key, At: e.now()}); code != "" || err != nil {
					t.Errorf("dépôt intercalé : %s %v", code, err)
				}
			}
			r := c.depot(h, "nouveau_pin", x)
			if !slept {
				t.Fatal("aucune attente")
			}
			if recopied {
				expect(t, r, 503, "pin_indisponible_temporaire") // la ligne a changé
				e.vaut(h, x, ev)
			} else {
				expect(t, r, 409, "defi_invalide") // refusé par la grappe, à l'application
			}
			if r, _ := e.record(h.uid); r.Depots != 1 {
				t.Fatalf("dépôt en attente appliqué : %+v", r)
			}
			ok(t, c.depot(h, "nouveau_pin", x))
		})
	}
}

// TestDepotPerimeSansAttente : le leader refuse un dépôt périmé avant toute
// attente et toute écriture, même pour un changement de grappe.
func TestDepotPerimeSansAttente(t *testing.T) {
	e := newEnv(t)
	h, c := enrolled(t, e, "u-perime")
	x := element(t)
	late := e.open("b")
	d := late.depotBody(h, h, "nouveau_pin", x, "")
	ok(t, c.depot(h, "nouveau_pin", x))
	l, since := e.line(h.uid), stampOf(e.now().Add(-31*24*time.Hour))
	l["grappePin"] = jcs.Object{"grappeId": "autre", "depuisLe": since}
	e.put("titulaires/"+h.uid, l) // écrite à l'instant : un changement de grappe attendrait
	e.f.Clock.OnSleep = func() { t.Error("attente d'un dépôt périmé") }
	expect(t, late.call("pin/deposer", d), 409, "defi_invalide")
	if gp := sub(e.line(h.uid), "grappePin"); gp["grappeId"] != "autre" || gp["depuisLe"] != since {
		t.Fatalf("grappePin réécrit par un dépôt périmé : %v", gp)
	}
}

// TestRangEtGrappe : le rang survit à l'arrêt du leader et au remplacement
// d'une VM.
func TestRangEtGrappe(t *testing.T) {
	e, h, x := pinCluster(t)
	run := func(c *ch, motif string) jcs.Object {
		return e.run(func() jcs.Object { return c.depot(h, motif, x) }, true)
	}
	old := e.leader()
	p := map[string]string{"a": "b", "b": "c", "c": "a"}[old]
	late := e.open(p)
	d := late.depotBody(h, h, "nouveau_pin", x, "")
	ok(t, run(e.open(old), "redepot"))
	e.f.Net.Remove(vm(old)) // leader arrêté
	e.ticks(60)
	if e.leader() == old {
		t.Fatal("pas de nouvelle élection")
	}
	expect(t, e.run(func() jcs.Object { return late.call("pin/deposer", d) }, true), 409, "defi_invalide")
	ok(t, run(late, "nouveau_pin"))
	e.ticks(grappe.AbsentTicks + 10)
	e.recreate(old, "europe-west9-"+old) // recréée vide : copie reçue de la grappe
	if !e.admitted(old) {
		t.Fatal("remplaçante non admise")
	}
	if r, _ := e.g(old).Record(h.uid); r.Depots != 3 {
		t.Fatalf("copie de la remplaçante : %+v", r)
	}
	back := e.open(old)
	d = back.depotBody(h, h, "redepot", x, "") // défi tiré sur la remplaçante
	ok(t, run(back, "nouveau_pin"))
	expect(t, e.run(func() jcs.Object { return back.call("pin/deposer", d) }, true), 409, "defi_invalide")
}
