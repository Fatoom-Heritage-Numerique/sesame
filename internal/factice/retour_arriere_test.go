package factice_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Fatoom-Heritage-Numerique/sesame/internal/factice"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/jcs"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/ports"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/registre"
)

// Version précédente d'une ligne remise à sa place, et décès caché par le
// nombre des lignes (ARCHITECTURE.md §6.3 ; décision 0081).

// restore remet sous d.Path, à l'heure courante, une version déjà signée.
func (e *env) restore(d ports.Doc) { e.f.Base.Tamper(d.Path, d.Data, e.now()) }

func (e *env) registre(h ports.Horloge, k ports.KMS) *registre.Registre {
	r := &registre.Registre{Base: e.f.Base, KMS: k, Stockage: e.f.Stockage, Horloge: h}
	if err := r.Load(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) state(path string) registre.State {
	l, err := e.registre(e.f.Clock, e.f.KMS).Read(context.Background(), path)
	if err != nil {
		e.t.Fatal(err)
	}
	return l.State
}

func TestAnnulationEffacee(t *testing.T) { // API.md §2.9
	e := newEnv(t)
	k := newCoffre(t, e, "u-retour")
	p := k.add("p-1", "proche", nil, "p@exemple.fr")
	id := str(ok(t, e.signal("u-retour", "insee")), "signalementId")
	before := e.f.Base.Doc("titulaires/u-retour/signalements/" + id)
	ok(t, e.open("a").cancel(k.h, id))
	e.restore(before)
	e.walkTo(e.now().Add(8 * 24 * time.Hour))
	if r := e.open("b").openCode(p.code, p.lookup); r["erreur"] != "code_refuse" {
		t.Fatalf("transmission malgré l'annulation : %v", r["statut"])
	}
}

func TestRevocationEffacee(t *testing.T) { // API.md §2.4, §2.6
	for _, n := range []int{1, 2} { // la version d'avant, puis celle d'encore avant
		e := newEnv(t)
		k := newCoffre(t, e, "u-retour")
		p := k.add("p-1", "proche", nil, "p@exemple.fr")
		q := k.add("p-2", "proche", nil, "q@exemple.fr")
		before := e.f.Base.Doc("titulaires/u-retour")
		if n == 2 {
			k.publish(t, q, q.gen+1)
		}
		c := e.open("a")
		ok(t, c.call("charte/generation", e.generation(c, k.h, p.contact, -1)))
		e.restore(before)
		c.life(k.h) // signerait de nouveau l'état d'avant
		if r := e.signal("u-retour", "insee"); r["statut"] == 200.0 {
			path := "titulaires/u-retour/signalements/" + str(sub(r, "corps"), "signalementId")
			d := e.f.Base.Doc(path).Data
			d["signaleLe"], d["transmissibleLe"] = stampOf(e.now().Add(-8*24*time.Hour)), stampOf(e.now().Add(-time.Second))
			e.put(path, d)
		}
		if r := e.open("b").openCode(p.code, p.lookup); r["erreur"] != "code_refuse" {
			t.Errorf("%d : ouverture par un proche révoqué : %v", n, r["statut"])
		}
	}
}

func TestGestesQuiFerment(t *testing.T) { // ARCHITECTURE.md §6.3 : la version d'avant est périmée dès la réponse
	const uid = "u-retour"
	line := "titulaires/" + uid
	gestes := map[string]func(t *testing.T, e *env, k *coffre) (path string, act func() jcs.Object){
		"rotation": func(t *testing.T, e *env, k *coffre) (string, func() jcs.Object) {
			c := e.open("a")
			return line, func() jcs.Object { return c.call("enroler", c.enrolBody(k.h, 2, k.h.pub, k.h)) }
		},
		"vie": func(t *testing.T, e *env, k *coffre) (string, func() jcs.Object) {
			c := e.open("a")
			return line, func() jcs.Object { return c.life(k.h) }
		},
		"inactivite": func(t *testing.T, e *env, k *coffre) (string, func() jcs.Object) {
			d := e.line(uid)
			d["vivantLe"] = stampOf(e.now().Add(-months))
			e.put(line, d)
			id := str(ok(t, e.signal(uid, "inactivite")), "signalementId")
			c := e.open("a")
			return line + "/signalements/" + id, func() jcs.Object { return c.life(k.h) }
		},
		"fiche": func(t *testing.T, e *env, k *coffre) (string, func() jcs.Object) {
			c := e.open("a")
			return line, func() jcs.Object {
				return c.call("alerte/fiche", e.fiche(c, k.h, 1, "titulaire@example.org", nil, k.h))
			}
		},
		"suppression": func(t *testing.T, e *env, k *coffre) (string, func() jcs.Object) {
			c := e.open("a")
			return line, func() jcs.Object {
				return c.call("titulaire/supprimer", jcs.Object{"jetonFatoom": e.oidc(e.cfg.EnvOverride["COMPTE_DECES"]), "uid": uid})
			}
		},
		"deces": func(t *testing.T, e *env, k *coffre) (string, func() jcs.Object) {
			return line, func() jcs.Object { return e.signal(uid, "acte") }
		},
		"refus": func(t *testing.T, e *env, k *coffre) (string, func() jcs.Object) {
			g := k.add("p-g", "gardien", "+33612345647", "g@exemple.fr")
			k.transmit(t, "insee")
			c, id, _ := k.session(t, g)
			return line, func() jcs.Object { return c.sid("session/refuser-role", id) }
		},
		"grappe": func(t *testing.T, e *env, k *coffre) (string, func() jcs.Object) {
			d := e.line(uid)
			d["grappePin"] = jcs.Object{"grappeId": "autre", "depuisLe": stampOf(e.now().Add(-31 * 24 * time.Hour))}
			e.put(line, d)
			c, x := e.open("a"), element(t)
			return line, func() jcs.Object { return c.depot(k.h, "nouveau_pin", x) }
		},
	}
	for name, prepare := range gestes {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			k := newCoffre(t, e, uid)
			path, act := prepare(t, e, k)
			e.put(path, e.f.Base.Doc(path).Data) // écrite à l'instant
			before := e.f.Base.Doc(path)
			ok(t, act())
			if e.state(path) != registre.Valid {
				t.Fatal("geste non inscrit")
			}
			e.restore(before)
			if e.state(path) != registre.Rejected {
				t.Fatal("version d'avant encore valide")
			}
		})
	}
}

// touchy est une horloge dont chaque attente appelle f.
type touchy struct {
	*factice.Clock
	f func()
}

func (c touchy) Sleep(ctx context.Context, d time.Duration) error {
	err := c.Clock.Sleep(ctx, d)
	c.f()
	return err
}

type slowKMS struct {
	ports.KMS
	f func()
}

func (k slowKMS) Sign(ctx context.Context, key string, msg []byte) ([]byte, error) {
	k.f()
	return k.KMS.Sign(ctx, key, msg)
}

func TestAttenteBornee(t *testing.T) { // ARCHITECTURE.md §6.2, §6.3
	ctx, path := context.Background(), "titulaires/u-attente"
	e := newEnv(t)
	enrolled(t, e, "u-attente")
	shut := func(r *registre.Registre) error {
		return r.Write(ctx, func(w *registre.Writer) error {
			l, err := w.Get(path)
			if err == nil {
				l.Doc["temoin"] = true
				w.Close(l, l.Doc)
			}
			return err
		})
	}
	// Ligne réécrite sans cesse : rien n'est inscrit, après 22 secondes au plus.
	start := e.now()
	r := e.registre(touchy{e.f.Clock, func() { e.put(path, e.line("u-attente")) }}, e.f.KMS)
	if err := shut(r); !errors.Is(err, registre.ErrUnavailable) || e.line("u-attente")["temoin"] != nil || e.now().Sub(start) > registre.MaxWait {
		t.Fatalf("ligne occupée : %v après %v", err, e.now().Sub(start))
	}
	// Demande abandonnée pendant l'attente.
	stop, cancel := context.WithCancel(ctx)
	cancel()
	r = e.registre(e.f.Clock, e.f.KMS)
	if err := r.Write(stop, func(w *registre.Writer) error {
		l, err := w.Get(path)
		w.Close(l, l.Doc)
		return err
	}); !errors.Is(err, registre.ErrUnavailable) {
		t.Fatalf("attente abandonnée : %v", err)
	}
	// Signatures trop lentes : ni la ligne ni chaine/tete ne sont écrites.
	head := e.f.Base.Doc(registre.Head).Data["epoque"]
	r = e.registre(e.f.Clock, slowKMS{e.f.KMS, func() { e.f.Clock.Advance(600 * time.Millisecond) }})
	if err := r.Write(ctx, func(w *registre.Writer) error { w.Put("titulaires/x", jcs.Object{}); return nil }); !errors.Is(err, registre.ErrUnavailable) ||
		e.f.Base.Doc(registre.Head).Data["epoque"] != head || e.f.Base.Doc("titulaires/x").Data != nil {
		t.Fatalf("écriture trop lente validée : %v", err)
	}
	// Ligne rejetée touchée sans cesse : le geste passe quand même.
	e.reject(path)
	r = e.registre(touchy{e.f.Clock, func() { e.reject(path) }}, e.f.KMS)
	if err := shut(r); err != nil || e.state(path) != registre.Valid {
		t.Fatalf("ligne rejetée : %v", err)
	}
}

// flood pose sous titulaires/{uid}/coll plus de lignes que Sésame n'en lit.
func (e *env) flood(uid, coll string, n int) func() {
	path := func(i int) string { return fmt.Sprintf("titulaires/%s/%s/%022d", uid, coll, i) }
	for i := range n {
		e.unsigned(path(i))
	}
	return func() {
		for i := range n {
			e.f.Base.Tamper(path(i), nil, e.now())
		}
	}
}

func TestDecesCacheParLeNombre(t *testing.T) { // API.md §2.4, §2.5, §2.9 ; ARCHITECTURE.md §6.3, §11.10
	e := newEnv(t)
	k := newCoffre(t, e, "u-noye")
	p := k.add("p-1", "proche", nil, "p@exemple.fr")
	k.fiche(t, nil)
	id := str(ok(t, e.signal("u-noye", "insee")), "signalementId")
	clean := e.flood("u-noye", "signalements", 1001)
	if s := sub(e.payload(str(ok(t, e.open("a").etat(k.h, nil, 0)), "etat"), false), "signalement"); s["signalementId"] != id {
		t.Fatalf("etat : %v", s)
	}
	if s := sub(ok(t, e.open("a").life(k.h)), "signalement"); s["signalementId"] != id {
		t.Fatalf("vie : %v", s)
	}
	expect(t, e.signal("u-noye", "acte"), 503, "registre_indisponible")
	e.walkTo(e.now().Add(6*24*time.Hour + 2*time.Hour))
	reminders, alerts := 0, 0
	for _, m := range e.sent("email") {
		if strings.Contains(m.Subject, "alerte_signalement_insee_rappel_email") {
			reminders++
		}
		if strings.Contains(m.Text, "alerte_ligne_rejetee_email") {
			alerts++
		}
	}
	if reminders != 2 || alerts < 6 || alerts > 7 {
		t.Fatalf("rappels %d, alertes %d", reminders, alerts)
	}
	if ev := strings.Join(eventsOf(e.bornes()), ","); !strings.Contains(ev, "ligne_rejetee") {
		t.Fatal("ligne_rejetee non publié")
	}
	ok(t, e.open("a").cancel(k.h, id))
	expect(t, e.open("a").etat(k.h, nil, 0), 503, "registre_indisponible") // plus de décès en cours à montrer
	e.walkTo(e.now().Add(2 * 24 * time.Hour))
	clean()
	expect(t, e.open("b").openCode(p.code, p.lookup), 403, "code_refuse")
}

func TestDecesRejeteCacheParLeNombre(t *testing.T) { // API.md §2.4, §2.5, §2.9
	e := newEnv(t)
	k := newCoffre(t, e, "u-noye")
	id := str(ok(t, e.signal("u-noye", "insee")), "signalementId")
	e.flood("u-noye", "signalements", 1001)
	e.reject("titulaires/u-noye/signalements/" + id)
	expect(t, e.open("a").etat(k.h, nil, 0), 409, "titulaire_indisponible")
	if s := sub(ok(t, e.open("a").life(k.h)), "signalement"); s["signalementId"] != id {
		t.Fatalf("vie : %v", s)
	}
	ok(t, e.open("a").cancel(k.h, id))
	if e.f.Base.Doc("titulaires/u-noye/signalements/" + id).Data["annuleLe"] == nil {
		t.Fatal("annulation non inscrite")
	}
}

func TestOuverturesAuDelaDuPlafond(t *testing.T) { // API.md §2.4, §2.5
	e := newEnv(t)
	k := newCoffre(t, e, "u-noye")
	id := str(ok(t, e.signal("u-noye", "insee")), "signalementId")
	path := func(i int) string { return fmt.Sprintf("titulaires/u-noye/ouvertures/%022d", i) }
	for i := range 10_001 {
		e.f.Base.Tamper(path(i), jcs.Object{"contactId": "p", "ouvertLe": stampOf(e.now().Add(time.Hour)), "sig": "AAAA"}, e.now())
	}
	since := stampOf(e.now().Add(-time.Hour))
	o := e.payload(str(ok(t, e.open("a").etat(k.h, since, 0)), "etat"), false)
	if sub(o, "signalement")["signalementId"] != id || len(o["ouvertures"].(jcs.Array)) != 0 || sub(o, "repere")["ouvertures"] != since {
		t.Fatalf("etat : %v", o)
	}
	o = ok(t, e.open("a").life(k.h))
	if sub(o, "signalement")["signalementId"] != id || len(o["ouvertures"].(jcs.Array)) != 0 {
		t.Fatalf("vie : %v", o)
	}
}
