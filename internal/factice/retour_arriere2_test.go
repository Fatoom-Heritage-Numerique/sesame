package factice_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Fatoom-Heritage-Numerique/sesame/internal/factice"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/jcs"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/ports"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/registre"
)

// Suite de retour_arriere_test.go : attentes, gestes simultanés, marges de
// temps et ligne recréée (ARCHITECTURE.md §6.2, §6.3 ; décision 0081).

// onSleep appelle steps, une étape par attente, puis plus rien.
func (e *env) onSleep(steps ...func()) {
	e.f.Clock.OnSleep = func() {
		if len(steps) > 0 {
			f := steps[0]
			steps = steps[1:]
			f()
		}
	}
}

// corrupt inscrit sous path une version de plus, comme Sésame l'écrirait, la
// rend, puis fait rejeter la ligne.
func (e *env) corrupt(path string) ports.Doc {
	e.put(path, e.f.Base.Doc(path).Data)
	d := e.f.Base.Doc(path)
	e.reject(path)
	return d
}

// hookBase appelle before avant chaque transaction, after à sa validation.
type hookBase struct {
	ports.Base
	before, after func()
}

func (b hookBase) Transaction(ctx context.Context, f func(ports.Tx) error) error {
	b.before()
	return b.Base.Transaction(ctx, func(tx ports.Tx) error {
		err := f(tx)
		b.after()
		return err
	})
}

func TestAnnulationLigneRejeteePendantAttente(t *testing.T) { // API.md §2.9
	e := newEnv(t)
	k := newCoffre(t, e, "u-retour")
	id := str(ok(t, e.signal("u-retour", "insee")), "signalementId")
	path := "titulaires/u-retour/signalements/" + id
	c := e.open("a")
	var copied ports.Doc
	e.onSleep(func() { copied = e.corrupt(path) })
	ok(t, c.cancel(k.h, id))
	e.restore(copied)
	if copied.Data == nil || e.state(path) != registre.Rejected {
		t.Fatal("version écrite pendant l'attente encore valide après l'annulation")
	}
}

func TestLigneRejeteeAvantPremiereLecture(t *testing.T) { // ARCHITECTURE.md §6.3
	e := newEnv(t)
	enrolled(t, e, "u-retour")
	path := "titulaires/u-retour"
	r := e.registre(e.f.Clock, e.f.KMS)
	var copied ports.Doc
	r.Base = hookBase{e.f.Base, func() {
		if copied.Data == nil { // demande retenue avant sa première lecture
			e.f.Clock.Advance(11 * time.Second)
			copied = e.corrupt(path)
		}
	}, func() {}}
	if err := r.Write(context.Background(), func(w *registre.Writer) error {
		l, err := w.Get(path)
		w.Close(l, l.Doc)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.restore(copied)
	if e.state(path) != registre.Rejected {
		t.Fatal("version d'avant encore valide")
	}
}

// reserved rend le nombre d'alertes inscrites (J0, J3, J6) du signalement.
func (e *env) reserved(path string) int {
	l, _ := e.f.Base.Doc(path).Data["alertesEnvoyeesLe"].(jcs.Array)
	return len(l)
}

func TestRappelAttend(t *testing.T) { // ARCHITECTURE.md §6.3, §11.10
	e := newEnv(t)
	k := newCoffre(t, e, "u-retour")
	k.fiche(t, nil)
	path := "titulaires/u-retour/signalements/" + str(ok(t, e.signal("u-retour", "insee")), "signalementId")
	e.walkTo(e.now().Add(71 * time.Hour))
	e.f.Clock.Advance(90 * time.Minute)
	e.put(path, e.f.Base.Doc(path).Data)
	e.f.Clock.Advance(29 * time.Second)
	start, sent := e.now(), len(e.sent("email"))
	tick(e)
	if e.reserved(path) != 1 || len(e.sent("email")) != sent || e.now() != start { // la boucle de fond n'attend jamais
		t.Fatalf("rappel sur une ligne récente : %d alertes, attente de %v", e.reserved(path), e.now().Sub(start))
	}
	e.advance(time.Hour)
	if e.reserved(path) != 2 || len(e.sent("email")) != sent+1 {
		t.Fatalf("rappel non repris : %d alertes", e.reserved(path))
	}
}

// Un rappel d'une autre VM juste avant l'annulation, sur une version valide
// remise pendant l'attente, puis copié et remis après elle.
func TestRappelPendantAnnulation(t *testing.T) { // API.md §2.9 ; ARCHITECTURE.md §6.3
	const drift = 2400 * time.Millisecond
	for _, cas := range []struct{ drift, reminder, wake time.Duration }{
		{drift, 10*time.Second - drift + 100*time.Millisecond, 10 * time.Second}, // horloge du leader en avance
		{0, 10*time.Second + 100*time.Millisecond, 10*time.Second + 300*time.Millisecond},
	} {
		var e *env
		var lead string
		for _, p := range []string{"a", "b", "c"} { // la VM en avance est le leader, qui fait la tâche horaire
			e = newEnv(t, func(o *factice.Options) { o.Decalage = map[string]time.Duration{p: cas.drift} })
			if lead = e.leader(); lead == p {
				break
			}
		}
		other := map[string]string{"a": "b", "b": "c", "c": "a"}[lead]
		k := newCoffre(t, e, "u-retour")
		id := str(ok(t, e.signal("u-retour", "insee")), "signalementId")
		path := "titulaires/u-retour/signalements/" + id
		e.walkTo(e.now().Add(71 * time.Hour))
		c := e.open(other)
		e.f.Clock.Advance(61 * time.Minute)
		e.put(path, e.f.Base.Doc(path).Data)
		valid := e.f.Base.Doc(path)
		e.reject(path)
		start := e.now()
		var copied ports.Doc
		e.onSleep(func() {
			e.f.Clock.Set(start)
			e.restore(valid)
			e.f.Clock.Set(start.Add(cas.reminder))
			tick(e)
			copied = e.f.Base.Doc(path)
			e.reject(path)
			e.f.Clock.Set(start.Add(cas.wake))
		})
		ok(t, c.cancel(k.h, id))
		if e.now().Sub(start) > 11*time.Second {
			t.Fatalf("annulation retenue %v", e.now().Sub(start))
		}
		e.restore(copied)
		if copied.Data == nil || e.state(path) != registre.Rejected {
			t.Errorf("écart %v : annulation effacée par la version d'un rappel", cas.drift)
		}
	}
}

func TestReveilTardif(t *testing.T) { // ARCHITECTURE.md §6.3 : rien n'est validé après l'attente admise
	e := newEnv(t)
	k := newCoffre(t, e, "u-retour")
	c := e.open("a")
	e.put("titulaires/u-retour", e.line("u-retour"))
	e.onSleep(func() { e.f.Clock.Advance(13 * time.Second) })
	expect(t, c.call("charte/generation", e.generation(c, k.h, "p-1", 1)), 503, "registre_indisponible")
	if sub(e.line("u-retour"), "chartes")["p-1"] != nil {
		t.Fatal("validé après l'attente admise")
	}
}

func TestLettresSurLigneRecente(t *testing.T) { // ARCHITECTURE.md §6.3, §11.9
	e := newEnv(t)
	k := newCoffre(t, e, "u-retour")
	k.add("p-l", "proche", nil, nil)
	path := "titulaires/u-retour/signalements/" + str(k.transmit(t, "insee"), "signalementId")
	e.f.Clock.Advance(time.Hour)
	e.put(path, e.f.Base.Doc(path).Data)
	tick(e)
	if len(e.f.Post.Sent()) != 0 || e.f.Base.Doc(path).Data["lettresEnvoyeesLe"] != nil {
		t.Fatal("lettres réservées sur une ligne récente")
	}
	e.advance(time.Hour)
	if n := len(e.f.Post.Sent()); n != 1 {
		t.Fatalf("lettres : %d", n)
	}
}

func TestProlongationDeTrenteInvitations(t *testing.T) { // ARCHITECTURE.md §6.2, §11.3, §11.9 ; R-VIE-07
	e := newEnv(t)
	k := newCoffre(t, e, "u-retour")
	k.transmit(t, "inactivite")
	e.advance(time.Hour)
	inv := func(i int) string { return "invitations/i-" + itoa(int64(i)) }
	old := stampOf(e.now())
	for i := range 30 {
		contact := "p-" + itoa(int64(i))
		e.put("titulaires/u-retour/lettres/"+contact, jcs.Object{"invitationLookup": "i-" + itoa(int64(i))})
		e.put(inv(i), jcs.Object{"uid": "u-retour", "contactId": contact, "expireLe": old})
	}
	path := "titulaires/u-retour/signalements/" + str(k.transmit(t, "insee"), "signalementId")
	left := func() (n int) {
		for i := range 30 {
			if e.f.Base.Doc(inv(i)).Data["expireLe"] == old {
				n++
			}
		}
		return n
	}
	e.f.Clock.Advance(time.Hour)
	signs := 0
	e.f.KMS.OnSign = func() { // une panne passagère : signatures trop lentes après 20 autres
		if signs++; signs > 20 && signs <= 60 {
			e.f.Clock.Advance(600 * time.Millisecond)
		}
		e.f.Clock.Advance(40 * time.Millisecond)
	}
	tick(e)
	if n := left(); n == 0 || n == 30 || e.f.Base.Doc(path).Data["lettresEnvoyeesLe"] != nil {
		t.Fatalf("panne passagère : %d invitations restantes, réservation %v", n, e.f.Base.Doc(path).Data["lettresEnvoyeesLe"])
	}
	logged := false
	for _, ev := range e.f.Journal.Events() {
		logged = logged || ev.Event == "invitations_non_prolongees"
	}
	if !logged {
		t.Fatal("échec non journalisé")
	}
	signs = 60 // 40 ms par signature
	e.advance(time.Hour)
	if n := left(); n != 0 || e.f.Base.Doc(path).Data["lettresEnvoyeesLe"] == nil || len(e.f.Post.Sent()) != 0 {
		t.Fatalf("invitations non prolongées : %d", n)
	}
}

func TestLigneRecreeeGardeLeDeces(t *testing.T) { // API.md §2.3, §2.5
	e := newEnv(t)
	k := newCoffre(t, e, "u-noye")
	const id = "BBBBBBBBBBBBBBBBBBBBBB" // perte que la reprise en cours répare : seule une version d'avant a écrit ce décès (décision 0083)
	e.put("titulaires/u-noye/signalements/"+id, jcs.Object{"signaleLe": stampOf(e.now()), "source": "acte", "deces": true,
		"transmissibleLe": stampOf(e.now().Add(7 * 24 * time.Hour)), "alertesEnvoyeesLe": jcs.Array{stampOf(e.now())},
		"dateDeces": "2026-11-01", "empreintePreuve": "sha256:00"})
	e.older("u-noye", jcs.Object{"dernierDeces": id})
	e.f.Base.Tamper("titulaires/u-noye", nil, e.now())
	c := e.open("a")
	clean := e.flood("u-noye", "signalements", 1001)
	again := func() jcs.Object { return c.expected(k.h, k.h) }
	expect(t, again(), 503, "registre_indisponible")
	if e.line("u-noye") != nil {
		t.Fatal("ligne recréée sans son décès")
	}
	clean()
	e.unsigned("titulaires/u-noye/signalements/AAAAAAAAAAAAAAAAAAAAAA") // un faux ne prend pas la place du vrai
	ok(t, again())
	if got := e.line("u-noye")["dernierDeces"]; got != id {
		t.Fatalf("dernierDeces : %v", got)
	}
	e.flood("u-noye", "signalements", 1001)
	if s := sub(e.payload(str(ok(t, e.open("a").etat(k.h, nil, 0)), "etat"), false), "signalement"); s["signalementId"] != id {
		t.Fatalf("etat : %v", s)
	}
}

func TestMargesDeTemps(t *testing.T) { // ARCHITECTURE.md §6.2 : 1 s de signatures, 1 s de validation, 2,5 s d'écart
	for _, drift := range []time.Duration{-2500 * time.Millisecond, 2500 * time.Millisecond} {
		for _, sign := range []time.Duration{500 * time.Millisecond, 1200 * time.Millisecond} { // deux signatures par écriture
			e := newEnv(t)
			r := e.registre(driftClock{e.f.Clock, drift}, slowKMS{e.f.KMS, func() { e.f.Clock.Advance(sign) }})
			r.Base = hookBase{e.f.Base, func() {}, func() { e.f.Clock.Advance(time.Second) }}
			err := r.Write(context.Background(), func(w *registre.Writer) error {
				e.f.Clock.Advance(3 * time.Second) // lectures lentes : sans effet sur la fraîcheur
				w.Put("titulaires/x", jcs.Object{})
				return nil
			})
			if (err == nil) != (sign < time.Second) {
				t.Errorf("écart %v, signature %v : %v", drift, sign, err)
			}
			if e.state(registre.Head) == registre.Rejected {
				t.Errorf("écart %v, signature %v : chaine/tete rejetée", drift, sign)
			}
		}
	}
}

type driftClock struct {
	*factice.Clock
	d time.Duration
}

func (c driftClock) Now() time.Time { return c.Clock.Now().Add(c.d) }

func TestGestesSimultanes(t *testing.T) { // API.md §6
	for _, name := range []string{"generation", "rotation"} {
		e := newEnv(t)
		k := newCoffre(t, e, "u-retour")
		c, other := e.open("a"), e.open("b")
		act := func() jcs.Object { return c.call("charte/generation", e.generation(c, k.h, "p-1", 1)) }
		if name == "rotation" {
			act = func() jcs.Object { return c.call("enroler", c.enrolBody(k.h, 2, k.h.pub, k.h)) }
		}
		start := e.now()
		var alive string
		e.onSleep(func() { alive = str(ok(t, other.life(k.h)), "vivantLe") }) // l'autre passe d'abord
		ok(t, act())
		if e.line("u-retour")["vivantLe"] != alive || alive == "" || e.now().Sub(start) > registre.MaxWait {
			t.Fatalf("%s : preuve de vie perdue, ou attente de %v", name, e.now().Sub(start))
		}
	}
	// Un troisième geste ne tient plus dans l'attente.
	e := newEnv(t)
	k := newCoffre(t, e, "u-retour")
	c := e.open("a")
	put := func() { e.put("titulaires/u-retour", e.line("u-retour")) }
	e.onSleep(put, put)
	expect(t, c.call("charte/generation", e.generation(c, k.h, "p-1", 1)), 503, "registre_indisponible")
}

func TestVieAttenteTotale(t *testing.T) { // API.md §2.4, §6 : une seule attente pour les deux écritures
	e := newEnv(t)
	k := newCoffre(t, e, "u-retour")
	line, put := "titulaires/u-retour", func(p string) { e.put(p, e.f.Base.Doc(p).Data) }
	d := e.line("u-retour")
	d["vivantLe"] = stampOf(e.now().Add(-months))
	e.put(line, d)
	report := line + "/signalements/" + str(ok(t, e.signal("u-retour", "inactivite")), "signalementId")
	c := e.open("a")
	put(line)
	start := e.now()
	e.onSleep(func() { put(line) }, func() { put(report) })
	expect(t, c.life(k.h), 503, "registre_indisponible")
	if w := e.now().Sub(start); w > registre.MaxWait || e.line("u-retour")["vivantLe"] == d["vivantLe"] {
		t.Fatalf("attente de %v, preuve %v", w, e.line("u-retour")["vivantLe"])
	}
	ok(t, e.open("a").life(k.h))
}

func TestChangementDeGrappeBorne(t *testing.T) { // API.md §2.12 ; ARCHITECTURE.md §9.3
	e := newEnv(t)
	k := newCoffre(t, e, "u-retour")
	d := e.line("u-retour")
	d["grappePin"] = jcs.Object{"grappeId": "autre", "depuisLe": stampOf(e.now().Add(-31 * 24 * time.Hour))}
	c := e.open("a")
	e.put("titulaires/u-retour", d)
	e.f.Base.Tamper("titulaires/u-retour", e.line("u-retour"), e.now().Add(4*time.Second)) // 14 secondes à attendre
	start := e.now()
	expect(t, c.depot(k.h, "nouveau_pin", element(t)), 503, "pin_indisponible_temporaire")
	if w := e.now().Sub(start); w > 12*time.Second {
		t.Fatalf("attente de %v", w)
	}
}

func TestDelaiDuRelais(t *testing.T) { // ARCHITECTURE.md §9.3
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(11 * time.Second) }))
	defer srv.Close()
	n := factice.HTTPReseau{Pairs: map[string]string{"b": srv.URL}, Self: func() []byte { return nil }}
	call := func(path string) error {
		l, err := n.Dial(context.Background(), "b")
		if err == nil {
			_, _, err = l.Call(context.Background(), path, nil)
		}
		return err
	}
	raft := make(chan error, 1)
	go func() { raft <- call("/interne/raft") }()
	if err := call("/interne/relais"); err != nil {
		t.Errorf("relais coupé : %v", err)
	}
	if <-raft == nil {
		t.Error("message Raft attendu plus de 10 secondes")
	}
}

func TestAttentesPlafonnees(t *testing.T) { // ARCHITECTURE.md §6.3 ; décision 0081
	e := newEnv(t)
	r := e.registre(e.f.Clock, e.f.KMS)
	shut := func(uid string, urgent bool) error { // sur une ligne écrite à l'instant
		path := "titulaires/" + uid
		e.put(path, jcs.Object{"etat": "actif"})
		return r.Write(context.Background(), func(w *registre.Writer) error {
			l, err := w.Get(path)
			w.Urgent = urgent
			w.Close(l, l.Doc)
			return err
		})
	}
	n, checked := 0, false
	e.f.Clock.OnSleep = func() { // chaque attente en ouvre une autre, d'un autre titulaire
		if n++; n < registre.MaxWaiting {
			_ = shut("u-"+itoa(int64(n)), false)
			return
		}
		e.f.Clock.OnSleep = nil
		start := e.now()
		if err := shut("u-autre", false); err == nil || e.now() != start {
			t.Errorf("attente au-delà du plafond : %v après %v", err, e.now().Sub(start))
		}
		if err := shut("u-autre", true); err != nil {
			t.Errorf("geste du titulaire retenu par d'autres comptes : %v", err)
		}
		checked = true
	}
	_ = shut("u-0", false)
	if !checked {
		t.Fatalf("plafond non atteint : %d attentes", n)
	}
	if err := shut("u-autre", false); err != nil {
		t.Fatalf("places non rendues : %v", err)
	}
}

func TestAttentesParTitulaire(t *testing.T) { // API.md §6
	for _, name := range []string{"vie", "annulation"} {
		e := newEnv(t)
		k := newCoffre(t, e, "u-retour")
		id := str(ok(t, e.signal("u-retour", "insee")), "signalementId")
		line := "titulaires/u-retour"
		put := func(p string) { e.put(p, e.f.Base.Doc(p).Data) }
		c := []*ch{e.open("a"), e.open("a"), e.open("a"), e.open("a")}
		publish := func(i int) jcs.Object {
			return c[i].call("charte/generation", e.generation(c[i], k.h, "p-"+itoa(int64(i)), 1))
		}
		checked := false
		e.onSleep(func() { put(line); publish(1) }, func() {
			put(line)
			start := e.now()
			expect(t, publish(2), 503, "registre_indisponible")
			if e.now() != start {
				t.Errorf("%s : troisième geste mis en attente", name)
			}
			if name == "vie" {
				ok(t, c[3].life(k.h))
			} else {
				put(line + "/signalements/" + id)
				ok(t, c[3].cancel(k.h, id))
			}
			if e.now() == start {
				t.Errorf("%s : aucune attente", name)
			}
			checked = true
		})
		put(line)
		publish(0)
		if !checked {
			t.Fatalf("%s : non joué", name)
		}
	}
}
