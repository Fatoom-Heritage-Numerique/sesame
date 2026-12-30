package factice_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Fatoom-Heritage-Numerique/sesame/internal/jcs"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/registre"
)

// Suite de ligne_rejetee_test.go : gestes du titulaire, sessions, rappels et
// alertes face à des lignes posées ou retirées, et témoin de reprise
// (ARCHITECTURE.md §6.3, §11.10 ; décision 0080).

func TestPreuveDeVieSansListe(t *testing.T) { // API.md §2.4, §2.8
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	p := k.add("p-1", "proche", nil, "p@exemple.fr")
	k.add("p-l", "proche", nil, nil)
	line := e.line("u-rejet")
	line["vivantLe"] = stampOf(e.now().Add(-months))
	e.put("titulaires/u-rejet", line)
	id := str(ok(t, e.signal("u-rejet", "inactivite")), "signalementId")
	path := func(i int) string { return fmt.Sprintf("titulaires/u-rejet/signalements/%022d", i) }
	for i := range 1001 {
		e.unsigned(path(i))
	}
	e.advance(time.Hour)
	alive := stampOf(e.now())
	expect(t, e.open("a").life(k.h), 503, "registre_indisponible")
	if got := e.line("u-rejet")["vivantLe"]; got != alive {
		t.Fatalf("preuve de vie non inscrite : %v", got)
	}
	for i := range 1001 {
		e.f.Base.Tamper(path(i), nil, e.now())
	}
	e.walkTo(e.now().Add(8 * 24 * time.Hour)) // l'échéance de l'inactivité passe, tâches horaires comprises
	expect(t, e.open("b").openCode(p.code, p.lookup), 403, "code_refuse")
	if n := len(e.f.Post.Sent()); n != 0 {
		t.Fatalf("lettres d'une inactivité éteinte : %d", n)
	}
	r := e.secours("u-rejet", "p-l")
	if ok(t, r)["commandee"] != false {
		t.Fatalf("lettre de secours d'une inactivité éteinte : %v", r)
	}
	// Une nouvelle absence ouvre un nouveau signalement ; la preuve suivante clôt les deux.
	line = e.line("u-rejet")
	line["vivantLe"] = stampOf(e.now().Add(-months))
	e.put("titulaires/u-rejet", line)
	old := e.f.Base.Doc("titulaires/u-rejet/signalements/" + id).Data
	old["signaleLe"] = line["vivantLe"]
	e.put("titulaires/u-rejet/signalements/"+id, old)
	id2 := str(ok(t, e.signal("u-rejet", "inactivite")), "signalementId")
	if id2 == id {
		t.Fatal("inactivité éteinte rendue pour la nouvelle")
	}
	if r := ok(t, e.open("a").life(k.h)); r["transmis"] != true || sub(r, "signalement")["annuleLe"] == nil {
		t.Fatalf("vie : %v", r)
	}
	if e.f.Base.Doc("titulaires/u-rejet/signalements/" + id).Data["closLe"] == nil {
		t.Fatal("inactivité éteinte jamais close")
	}
}

func TestSessionSansTransmission(t *testing.T) { // API.md §2.15, §2.17, §2.19
	for _, cas := range []string{"cles", "code", "identite", "vie"} {
		e := newEnv(t)
		k := newCoffre(t, e, "u-rejet")
		p := k.add("p-1", "proche", nil, "p@exemple.fr")
		path := "titulaires/u-rejet/signalements/" + str(k.transmit(t, "inactivite"), "signalementId")
		c := e.open("b")
		o := ok(t, c.openCode(p.code, p.lookup))
		id := str(o, "sessionId")
		if cas == "cles" || cas == "vie" {
			ok(t, c.sid("session/verifier", id, "otp", k.otp(o)))
			ok(t, c.sid("session/ouvrir-cles", id, "enveloppes", jcs.Array{}))
		}
		if cas == "identite" {
			ok(t, c.sid("session/identite/bascule", id))
			ok(t, c.sid("session/identite/demarrer", id))
			e.f.Identity.Verdict(lea)
		}
		if cas == "vie" { // retour servi par une autre instance
			ok(t, e.open("a").life(k.h))
		}
		e.f.Base.Tamper(path, nil, e.now())
		n := len(e.notes("ouvertureNotifiee"))
		switch cas {
		case "code":
			expect(t, c.sid("session/verifier", id, "otp", k.otp(o)), 410, "session_expiree")
		case "identite":
			expect(t, c.sid("session/identite/verifier", id), 410, "session_expiree")
		default:
			expect(t, c.sid("session/ouvrir-cles", id, "enveloppes", jcs.Array{}), 410, "session_expiree")
		}
		if len(e.notes("ouvertureNotifiee")) != n {
			t.Errorf("%s : ouverture inscrite sans transmission", cas)
		}
	}
}

func TestTemoinDeReprise(t *testing.T) { // ARCHITECTURE.md §6.3, §8.1
	ctx := context.Background()
	e := newEnv(t)
	version := func() *registre.Borne {
		r := &registre.Registre{Base: e.f.Base, KMS: e.f.KMS, Stockage: e.f.Stockage, Horloge: e.f.Clock}
		if err := r.Load(ctx); err != nil {
			t.Fatal(err)
		}
		return &registre.Borne{R: r, KMS: e.f.KMS, Stockage: e.f.Stockage, Horloge: e.f.Clock,
			ImageDigest: "sha256:" + strings.Repeat("7", 64), Reprise: &registre.Reprise{SansSauvegarde: true}}
	}
	b := version()
	e.f.Stockage.Set("Create:audit", true) // aucune création possible dès le départ
	if b.Load(ctx) == nil || b.UpToDate(ctx) {
		t.Fatal("constante admise sans témoin")
	}
	e.f.Stockage.Set("Create:audit", false)
	if b = version(); b.Load(ctx) != nil || !b.UpToDate(ctx) {
		t.Fatal("première version en échec")
	}
	e.f.Clock.Advance(time.Hour) // redémarrage avant la première borne
	if b = version(); b.Load(ctx) != nil || !b.UpToDate(ctx) {
		t.Fatal("redémarrage en échec dans les 2 heures")
	}
	e.f.Clock.Advance(time.Hour + time.Minute) // toujours aucune borne
	if b.UpToDate(ctx) {
		t.Fatal("constante admise plus de 2 heures")
	}
	if b = version(); b.Load(ctx) != nil || b.UpToDate(ctx) {
		t.Fatal("constante de nouveau admise après un redémarrage")
	}
}

func TestAnnulationRejouee(t *testing.T) { // API.md §2.9
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	id := str(ok(t, e.signal("u-rejet", "insee")), "signalementId")
	first := sub(ok(t, e.open("a").cancel(k.h, id)), "signalement")
	e.walkTo(e.now().Add(9 * 24 * time.Hour))
	e.unsigned("titulaires/u-rejet/signalements/AAAAAAAAAAAAAAAAAAAAAA")
	r := ok(t, e.open("a").cancel(k.h, id))
	if sub(r, "signalement")["annuleLe"] != first["annuleLe"] || e.payload(str(r, "recu"), false)["annuleLe"] != first["annuleLe"] {
		t.Fatalf("annulation rejouée : %v", r)
	}
	if n := len(e.notes("signalementAnnule")); n != 1 {
		t.Fatalf("notifications : %d", n)
	}
}

func TestAnnulationFausseApresEcheance(t *testing.T) { // API.md §2.9
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	id := str(k.transmit(t, "insee"), "signalementId")
	path := "titulaires/u-rejet/signalements/" + id
	d := e.f.Base.Doc(path).Data
	d["annuleLe"] = stampOf(e.now()) // jamais annulé par Sésame
	e.f.Base.Tamper(path, d, e.now())
	expect(t, e.open("a").cancel(k.h, id), 409, "deja_transmis")
}

func TestRappelsMalgreFauxSignalement(t *testing.T) { // ARCHITECTURE.md §11.10
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	k.fiche(t, nil)
	ok(t, e.signal("u-rejet", "insee"))
	e.unsigned("titulaires/u-rejet/signalements/AAAAAAAAAAAAAAAAAAAAAA")
	e.walkTo(e.now().Add(7 * 24 * time.Hour))
	n := 0
	for _, m := range e.sent("email") {
		if strings.Contains(m.Subject, "alerte_signalement_insee_rappel_email") {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("rappels du vrai signalement : %d", n)
	}
}

func TestFicheLigneFausse(t *testing.T) { // ARCHITECTURE.md §6.3, §11.10
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	k.fiche(t, nil)
	d := e.line("u-rejet")
	d["vivantLe"] = stampOf(e.now().Add(-time.Hour)) // sig fausse
	e.f.Base.Tamper("titulaires/u-rejet", d, e.now())
	n := len(e.sent("email"))
	e.advance(10 * time.Minute)
	expect(t, e.open("a").etat(k.h, nil, 0), 409, "titulaire_indisponible")
	e.advance(10 * time.Minute)
	e.advance(10 * time.Minute)
	if len(e.sent("email")) != n {
		t.Fatal("alerte envoyée par la fiche d'une ligne à la sig fausse")
	}
	if ev := strings.Join(eventsOf(e.bornes()), ","); !strings.Contains(ev, "alerte_refusee") || !strings.Contains(ev, "ligne_rejetee") {
		t.Fatalf("événements publiés : %s", ev)
	}
}
