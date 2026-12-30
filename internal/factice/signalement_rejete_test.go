package factice_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Fatoom-Heritage-Numerique/sesame/internal/jcs"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/ports"
)

// Lignes rejetées à la lecture (ARCHITECTURE.md §6.3 ; décision 0078) : un
// signalement, une lettre ou un document d'identité dont la sig ou la
// fraîcheur est refusée ne vaut jamais comme un fait inscrit.

// unsigned pose sous path un signalement de décès à terme que Sésame n'a pas
// signé.
func (e *env) unsigned(path string) {
	e.f.Base.Tamper(path, jcs.Object{"signaleLe": stampOf(e.now().Add(-8 * 24 * time.Hour)), "transmissibleLe": stampOf(e.now().Add(-time.Second)),
		"source": "insee", "deces": true, "alertesEnvoyeesLe": jcs.Array{}, "ecritLe": stampOf(e.now()), "sig": "AAAA"}, e.now())
}

func TestSignalementRejete(t *testing.T) { // API.md §2.4, §2.5, §2.8, §2.10, §2.14
	for _, cas := range []string{"signature", "fraicheur"} {
		t.Run(cas, func(t *testing.T) {
			e := newEnv(t)
			k := newCoffre(t, e, "u-rejet")
			p := k.add("p-1", "proche", nil, "p@exemple.fr")
			g := k.add("p-g", "gardien", "+33612345647", "g@exemple.fr")
			l := k.add("p-l", "proche", nil, nil)
			k.fiche(t, nil)
			if cas == "signature" {
				e.unsigned("titulaires/u-rejet/signalements/AAAAAAAAAAAAAAAAAAAAAA")
			} else {
				s := k.transmit(t, "insee")
				e.reject("titulaires/u-rejet/signalements/" + str(s, "signalementId"))
			}
			expect(t, e.open("b").openCode(p.code, p.lookup), 403, "code_refuse")
			expect(t, e.open("b").openCode(g.code, g.lookup), 403, "code_refuse")
			expect(t, e.secours("u-rejet", l.contact), 409, "titulaire_indisponible")
			expect(t, e.signal("u-rejet", "insee"), 409, "titulaire_indisponible")
			expect(t, e.open("a").etat(k.h, nil, 0), 409, "titulaire_indisponible")
			alive := e.line("u-rejet")["vivantLe"]
			e.advance(time.Minute)
			o := ok(t, e.open("a").life(k.h))
			if o["transmis"] != false || o["signalement"] == nil || o["vivantLe"] == alive || e.line("u-rejet")["vivantLe"] != o["vivantLe"] { // inscrite (décision 0080)
				t.Fatalf("vie : %v", o)
			}
			e.advance(time.Hour) // tâche horaire : aucune lettre
			if len(e.f.Post.Sent()) != 0 || e.f.Base.Doc("titulaires/u-rejet/lettres/p-l").Data != nil {
				t.Fatal("lettre faite sur un signalement rejeté")
			}
			alerts := 0
			for _, m := range e.sent("email") {
				if strings.HasPrefix(m.Text, "Texte de test alerte_ligne_rejetee_email.") {
					alerts++
				}
			}
			if alerts != 1 {
				t.Fatal("titulaire non alerté une fois de la ligne rejetée")
			}
		})
	}
}

func TestSignalementRejeteAnnule(t *testing.T) { // API.md §2.9 : une annulation peut réécrire un signalement rejeté
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	p := k.add("p-1", "proche", nil, "p@exemple.fr")
	id := str(ok(t, e.signal("u-rejet", "insee")), "signalementId")
	e.reject("titulaires/u-rejet/signalements/" + id)
	expect(t, e.open("a").etat(k.h, nil, 0), 409, "titulaire_indisponible")
	ok(t, e.open("a").cancel(k.h, id))
	ok(t, e.open("a").etat(k.h, nil, 0))
	expect(t, e.open("b").openCode(p.code, p.lookup), 403, "code_refuse")
}

func TestSessionSignalementRejete(t *testing.T) { // API.md §2.15, §2.19
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	p := k.add("p-1", "proche", nil, "p@exemple.fr")
	path := "titulaires/u-rejet/signalements/" + str(k.transmit(t, "insee"), "signalementId")
	c, id, _ := k.session(t, p)
	c2 := e.open("b")
	o := ok(t, c2.openCode(p.code, p.lookup))
	e.reject(path)
	expect(t, c.sid("session/ouvrir-cles", id, "enveloppes", jcs.Array{}), 410, "session_expiree")
	expect(t, c2.sid("session/verifier", str(o, "sessionId"), "otp", k.otp(o)), 410, "session_expiree")
	if n := len(e.notes("ouvertureNotifiee")); n != 1 {
		t.Fatalf("ouvertures notifiées : %d", n)
	}
}

func TestLettreRejetee(t *testing.T) { // API.md §2.10 ; ARCHITECTURE.md §11.3 (prolongation)
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	l := k.add("p-l", "proche", nil, nil)
	k.transmit(t, "inactivite")
	e.advance(time.Hour)
	path := "titulaires/u-rejet/lettres/" + l.contact
	inv := "invitations/" + str(e.f.Base.Doc(path).Data, "invitationLookup")
	before := e.f.Base.Doc(inv).Data["expireLe"]
	e.reject(path)
	expect(t, e.secours("u-rejet", l.contact), 409, "titulaire_indisponible")
	k.transmit(t, "insee")
	e.advance(time.Hour)
	if e.f.Base.Doc(inv).Data["expireLe"] != before || len(e.f.Post.Sent()) != 1 {
		t.Fatal("invitation d'une lettre rejetée prolongée")
	}
}

func TestProlongationAutreTitulaire(t *testing.T) { // ARCHITECTURE.md §11.3
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	l := k.add("p-l", "proche", nil, nil)
	k.transmit(t, "inactivite")
	e.advance(time.Hour)
	inv := "invitations/" + str(e.f.Base.Doc("titulaires/u-rejet/lettres/"+l.contact).Data, "invitationLookup")
	d := e.f.Base.Doc(inv).Data
	d["uid"] = "u-autre"
	e.put(inv, d)
	k.transmit(t, "insee")
	e.advance(time.Hour)
	if e.f.Base.Doc(inv).Data["expireLe"] != d["expireLe"] {
		t.Fatal("invitation d'un autre titulaire prolongée")
	}
}

func TestIdentiteRejetee(t *testing.T) { // API.md §2.16, §2.17
	e := newEnv(t)
	k := newCoffre(t, e, "u-rejet")
	p := k.add("p-1", "proche", nil, "p@exemple.fr")
	k.transmit(t, "insee")
	open := func() (*ch, string) {
		c := e.open("b")
		id := str(ok(t, c.openCode(p.code, p.lookup)), "sessionId")
		ok(t, c.sid("session/identite/bascule", id))
		return c, id
	}
	path := "titulaires/u-rejet/identites/" + p.contact
	c1, id1 := open()
	ok(t, c1.sid("session/identite/demarrer", id1))
	e.f.Identity.Verdict(ports.Verification{Status: "verified", FirstName: "Léa", LastName: "Martin", BirthDate: "1990-05-04"})
	c2, id2 := open()
	e.put(path, jcs.Object{"essaisIdentite": 3, "bloqueJusquau": stampOf(e.now().Add(20 * time.Hour)),
		"redactionsEnAttente": jcs.Array{jcs.Object{"verificationId": "vs_autre", "depuisLe": stampOf(e.now())}}})
	e.reject(path)
	expect(t, c1.sid("session/identite/verifier", id1), 410, "session_expiree")
	expect(t, c2.sid("session/identite/demarrer", id2), 410, "session_expiree")
	e.advance(time.Hour) // tâche horaire : rien n'est demandé au prestataire d'après un document rejeté
	if len(e.f.Identity.Redacted) != 0 {
		t.Fatalf("suppressions demandées : %v", e.f.Identity.Redacted)
	}
}
