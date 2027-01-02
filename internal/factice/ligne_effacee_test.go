package factice_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Fatoom-Heritage-Numerique/sesame/internal/jcs"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/ports"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/primitives"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/registre"
)

// Ligne d'un titulaire effacée hors de l'enclave, puis enrôlement rejoué
// (ARCHITECTURE.md §6.2, §6.4 ; décision 0083).

func inscribedPath(uid string) string {
	return "lignes/" + hexOf(primitives.SHA256([]byte(uid)))
}

func (e *env) erase(uid string) { e.f.Base.Tamper("titulaires/"+uid, nil, time.Time{}) }

// older fait réécrire la ligne de l'uid par une version d'avant celle en
// service, après changes.
func (e *env) older(uid string, changes jcs.Object) {
	e.t.Helper()
	r := e.registre(e.f.Clock, e.f.KMS)
	r.ImageDigest = "sha256:avant"
	if err := r.Write(context.Background(), func(w *registre.Writer) error {
		l, err := w.Get("titulaires/" + uid)
		for k, v := range changes {
			l.Doc[k] = v
		}
		w.Put(l.Path, l.Doc)
		return err
	}); err != nil {
		e.t.Fatal(err)
	}
}

// expected est un enrôlement contre la clé attendue from, sous la clé de to.
func (c *ch) expected(from, to *titulaire) jcs.Object {
	b := c.enrolBody(from, 1, to.pub, from)
	b["cleViePubAttendue"] = b64(from.pub)
	return c.call("enroler", b)
}

// replays rejoue l'enrôlement de h : avec sa preuve, puis, pendant la reprise
// que porte la version de test, contre une clé que le client fournit.
func (e *env) replays(t *testing.T, h *titulaire) {
	t.Helper()
	c := e.open("a")
	expect(t, c.call("enroler", c.enrolBody(h, 1, h.pub, h)), 409, "titulaire_indisponible")
	other := newTitulaire(h.uid)
	expect(t, c.expected(other, other), 409, "titulaire_indisponible")
	if e.line(h.uid) != nil {
		t.Fatal("ligne recréée")
	}
}

func TestLigneEffaceeGardeLaRevocation(t *testing.T) { // API.md §2.3, §2.4
	e := newEnv(t)
	k := newCoffre(t, e, "u-efface")
	p := k.add("p-g", "gardien", "+33600000001", nil)
	k.session(t, p)
	c := e.open("a")
	ok(t, c.call("charte/generation", e.generation(c, k.h, p.contact, 2))) // révoqué ; le client sert encore l'ancienne charte
	expect(t, e.open("b").openCode(p.code, p.lookup), 403, "code_refuse")
	e.erase(k.h.uid)
	e.replays(t, k.h)
	expect(t, e.open("b").openCode(p.code, p.lookup), 403, "code_refuse")
	for _, r := range []jcs.Object{e.open("a").life(k.h), e.open("a").etat(k.h, nil, 0)} {
		expect(t, r, 409, "titulaire_indisponible")
		if r["details"] != nil { // aucune reprise ne rétablit une ligne perdue par la version en service
			t.Fatalf("details : %v", r)
		}
	}
}

func TestLigneEffaceeApresChaqueGeste(t *testing.T) { // ARCHITECTURE.md §6.2
	for name, act := range map[string]func(t *testing.T, e *env, k *coffre, c *ch){
		"vie": func(t *testing.T, e *env, k *coffre, c *ch) { ok(t, c.life(k.h)) },
		"rotation": func(t *testing.T, e *env, k *coffre, c *ch) {
			ok(t, c.call("enroler", c.enrolBody(k.h, 2, k.h.pub, k.h)))
		},
		"fiche": func(t *testing.T, e *env, k *coffre, c *ch) { k.fiche(t, nil) },
		"deces": func(t *testing.T, e *env, k *coffre, c *ch) { ok(t, e.signal(k.h.uid, "insee")) },
		"refus": func(t *testing.T, e *env, k *coffre, c *ch) {
			s, id, _ := k.session(t, k.add("p-g", "gardien", "+33600000001", nil))
			ok(t, s.sid("session/refuser-role", id))
		},
		"suppression": func(t *testing.T, e *env, k *coffre, c *ch) {
			ok(t, c.call("titulaire/supprimer", jcs.Object{"jetonFatoom": e.oidc(e.cfg.EnvOverride["COMPTE_DECES"]), "uid": k.h.uid}))
			expect(t, c.call("enroler", c.enrolBody(k.h, 2, k.h.pub, k.h)), 409, "titulaire_indisponible") // définitif (API.md §2.11)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			k := newCoffre(t, e, "u-efface")
			act(t, e, k, e.open("a"))
			e.erase(k.h.uid)
			e.replays(t, k.h)
		})
	}
	t.Run("pin", func(t *testing.T) {
		e, h, _ := pinCluster(t)
		e.erase(h.uid)
		e.replays(t, h)
	})
}

func TestCreationInterrompue(t *testing.T) { // API.md §2.3
	e := newEnv(t)
	h := newTitulaire("u-coupe")
	c := e.open("a")
	e.f.KMS.Set("Sign", true) // panne entre le marqueur et la ligne
	expect(t, c.call("enroler", c.enrolBody(h, 1, h.pub, nil)), 503, "registre_indisponible")
	e.f.KMS.Set("Sign", false)
	if m, _ := e.f.Stockage.Read(t.Context(), "inscrits", markerPath(h.uid)); m == nil || e.line(h.uid) != nil {
		t.Fatal("création non interrompue")
	}
	ok(t, c.call("enroler", c.enrolBody(h, 1, h.pub, h)))
	// Ligne jamais réécrite : rien à protéger, le rejeu la recrée.
	e.erase(h.uid)
	ok(t, c.call("enroler", c.enrolBody(h, 1, h.pub, h)))
	// Sans l'objet, aucun geste ne s'inscrit : rien ne reste à réparer.
	e.f.Stockage.Set("Create:inscrits", true)
	expect(t, c.call("charte/generation", e.generation(c, h, "p1", 2)), 503, "registre_indisponible")
	if e.line(h.uid)["inscrite"] != nil || len(sub(e.line(h.uid), "chartes")) != 0 {
		t.Fatalf("geste inscrit sans l'objet : %v", e.line(h.uid))
	}
	e.f.Stockage.Set("Create:inscrits", false)
	ok(t, c.call("charte/generation", e.generation(c, h, "p1", 2)))
	e.f.Stockage.Set("Create:inscrits", true) // un seul appel au bucket par ligne
	ok(t, c.call("charte/generation", e.generation(c, h, "p1", 3)))
	e.f.Stockage.Set("Create:inscrits", false)
	e.erase(h.uid)
	e.replays(t, h)
}

// Un rejeu jugé avant que la ligne existe aboutit après sa création par une
// autre VM, une réécriture et son effacement.
func TestRejeuRetarde(t *testing.T) { // ARCHITECTURE.md §6.2
	e := newEnv(t)
	h := newTitulaire("u-tard")
	a, b := e.open("a"), e.open("b")
	e.f.KMS.OnSign = func() {
		e.f.KMS.OnSign = nil
		ok(t, b.call("enroler", b.enrolBody(h, 1, h.pub, h)))
		ok(t, b.call("enroler", b.enrolBody(h, 1, h.pub, h))) // rescellement, sans attente
		e.erase(h.uid)
	}
	expect(t, a.call("enroler", a.enrolBody(h, 1, h.pub, h)), 503, "registre_indisponible")
	if e.line(h.uid) != nil {
		t.Fatal("ligne recréée par une demande retardée")
	}
	e.replays(t, h)
}

func TestReprisePosterieure(t *testing.T) { // ARCHITECTURE.md §6.4
	e := newEnv(t)
	c := e.open("a")
	h := newTitulaire("u-sans-marqueur") // marqueur disparu (THREAT_MODEL.md, limite 55)
	e.f.Stockage.Put("inscrits", inscribedPath(h.uid), []byte(`{"v":1}`), e.now())
	r := c.life(h)
	expect(t, r, 409, "titulaire_indisponible")
	if r["details"] != nil { // sans marqueur, rien à reprendre
		t.Fatalf("details : %v", r)
	}
	expect(t, c.call("titulaire/supprimer", jcs.Object{"jetonFatoom": e.oidc(e.cfg.EnvOverride["COMPTE_DECES"]), "uid": h.uid}), 409, "titulaire_indisponible")
	expect(t, c.call("enroler", c.enrolBody(h, 1, h.pub, nil)), 409, "titulaire_indisponible")

	k := newTitulaire("u-reprise")
	c.enrol(k)
	e.older(k.uid, nil) // seule une version d'avant l'a réécrite
	e.erase(k.uid)
	if r := c.life(k); sub(r, "details")["reprise"] != true {
		t.Fatalf("details : %v", r)
	}
	expect(t, c.call("enroler", c.enrolBody(k, 1, k.pub, k)), 409, "titulaire_indisponible") // rejeu sans reprise
	next := newTitulaire(k.uid)
	ok(t, c.expected(k, next))
	// Recréée par la version en service, elle ne l'est pas deux fois.
	e.erase(k.uid)
	e.replays(t, k)
	e.replays(t, next)
}

// Ligne inscrite par une version d'avant, révocation par la version en
// service, puis effacement.
func TestRevocationPendantLaReprise(t *testing.T) { // ARCHITECTURE.md §6.4
	e := newEnv(t)
	k := newCoffre(t, e, "u-revoque")
	p := k.add("p-g", "gardien", "+33600000001", nil)
	e.older(k.h.uid, nil)
	c := e.open("a")
	ok(t, c.call("charte/generation", e.generation(c, k.h, p.contact, 2)))
	e.erase(k.h.uid)
	e.replays(t, k.h)
	expect(t, e.open("b").openCode(p.code, p.lookup), 403, "code_refuse")
}

// secondCreate refuse la deuxième création d'objet, et les suivantes.
type secondCreate struct {
	ports.Stockage
	n *int
}

func (s secondCreate) Create(ctx context.Context, bucket, name string, content []byte) error {
	if *s.n++; *s.n > 1 {
		return errors.New("panne")
	}
	return s.Stockage.Create(ctx, bucket, name, content)
}

// Panne entre les deux objets : la ligne, jamais réécrite, ne passe pas pour
// réécrite par une version d'avant.
func TestPanneEntreLesObjets(t *testing.T) { // ARCHITECTURE.md §6.2, §6.4
	e := newEnv(t)
	h := newTitulaire("u-entre")
	e.open("a").enrol(h)
	r := e.registre(e.f.Clock, e.f.KMS)
	r.ImageDigest, r.Stockage = e.cfg.ImageDigest(), secondCreate{e.f.Stockage, new(int)}
	if r.Write(context.Background(), func(w *registre.Writer) error {
		l, err := w.Get("titulaires/" + h.uid)
		w.Put(l.Path, l.Doc)
		return err
	}) == nil || e.line(h.uid)["inscrite"] != nil {
		t.Fatal("ligne réécrite sans ses objets")
	}
	e.erase(h.uid)
	e.replays(t, h)
}

func TestLigneJamaisReecriteCleDuMarqueur(t *testing.T) { // API.md §2.3
	e := newEnv(t)
	c := e.open("a")
	h := newTitulaire("u-neuf")
	c.enrol(h)
	e.erase(h.uid)
	other, next := newTitulaire(h.uid), newTitulaire(h.uid)
	expect(t, c.expected(other, other), 409, "titulaire_indisponible")
	// Une validation refusée puis refaite ne bloque pas le ré-enrôlement.
	e.f.KMS.OnSign = func() {
		e.f.KMS.OnSign = nil
		c2 := e.open("b")
		c2.enrol(newTitulaire("u-autre"))
	}
	ok(t, c.expected(h, next))
	// Ni l'ancienne clé ni une autre ne la recrée ensuite.
	e.erase(h.uid)
	e.replays(t, h)
	// Objets impossibles à créer : la ligne est là, le rescellement les crée.
	g := newTitulaire("u-panne")
	c = e.open("c")
	c.enrol(g)
	e.erase(g.uid)
	e.f.Stockage.Set("Create:inscrits", true)
	expect(t, c.expected(g, g), 503, "registre_indisponible")
	e.f.Stockage.Set("Create:inscrits", false)
	ok(t, c.call("enroler", c.enrolBody(g, 1, g.pub, g)))
	e.erase(g.uid)
	e.replays(t, g)
}
