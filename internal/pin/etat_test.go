package pin

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Fatoom-Heritage-Numerique/sesame/internal/vecteurs"
)

// CompteurPin est le vecteur compteurPin (testdata/vecteurs/compteurPin.json),
// écrit par outils/generer-compteurpin.
type CompteurPin struct {
	Appels []struct {
		Route, Motif string
		Le           time.Time
	}
	Apres []struct {
		Reponse         string
		ReessayerLe     *time.Time
		EssaisRestants  int
		ProchainEssaiLe *time.Time
		Evaluations     int64
	}
}

func readCompteurPin(t *testing.T) CompteurPin {
	t.Helper()
	f, err := vecteurs.Read("compteurPin.json")
	if err != nil || len(f.Vectors) != 1 || f.Vectors[0].Name != "compteurPin/suite" {
		t.Fatalf("compteurPin.json : %v", err)
	}
	var v CompteurPin
	if json.Unmarshal(f.Vectors[0].Inputs, &v) != nil || json.Unmarshal(f.Vectors[0].Outputs, &v) != nil || len(v.Appels) != len(v.Apres) {
		t.Fatal("compteurPin.json illisible")
	}
	return v
}

// TestCompteurPin rejoue le vecteur compteurPin sur Apply (PEV-02, PDP-01,
// PDP-03, PDP-13, API.md §2.12, §2.13 ; R-PIN-02, R-PIN-15).
func TestCompteurPin(t *testing.T) {
	v := readCompteurPin(t)
	records := map[string]*Record{}
	for i, a := range v.Appels {
		op := Op{UID: "u", Motif: a.Motif, At: a.Le}
		if a.Motif != "" && a.Motif != "ouverture" {
			op.Key = make([]byte, 32)
			op.Key[0] = byte(i + 1)
			op.Rang = rang(records["u"]) // chaque dépôt part d'un défi tiré juste avant lui
		}
		code, r := Apply(records, op)
		want := v.Apres[i]
		got := map[string]string{"": "evaluation", "pin_bloque": "pin_bloque", "trop_d_essais": "trop_d_essais"}[code]
		if code == "" && a.Motif == "ouverture" {
			got = "ouverture"
		}
		if code == "" && r.Left == 0 { // 10ᵉ essai : décompté, sans évaluation
			got = "pin_bloque"
		}
		next := (*time.Time)(nil)
		if !r.Next.IsZero() {
			next = &r.Next
		}
		if got != want.Reponse || r.Left != want.EssaisRestants || r.Evals != want.Evaluations ||
			(next == nil) != (want.ProchainEssaiLe == nil) || next != nil && !next.Equal(*want.ProchainEssaiLe) ||
			code == "trop_d_essais" && !r.Next.Equal(*want.ReessayerLe) || (r.Left == 0) != (r.Key == nil) {
			t.Fatalf("appel %d (%s %s) : %s, %+v ; attendu %+v", i+1, a.Route, a.Motif, code, r, want)
		}
	}
}

// TestApplySansPanique : une entrée fautive est rejetée sans panique.
func TestApplySansPanique(t *testing.T) { // « Entrées malformées »
	records := map[string]*Record{}
	for _, op := range []Op{{UID: "u"}, {UID: "u", Motif: "inconnu", Key: make([]byte, 32)}, {UID: "u", Motif: "redepot"},
		{UID: "u", Motif: "ouverture"}, {UID: "", Motif: "nouveau_pin", Key: make([]byte, 31)}} {
		if code, _ := Apply(records, op); code == "" {
			t.Fatalf("%+v admise", op)
		}
	}
	if len(records) != 0 {
		t.Fatal("enregistrement créé par une entrée refusée")
	}
}

// TestRangDesDepots : un nouveau_pin ou un redepot ne s'applique que si aucun
// dépôt ne l'a été depuis le tirage de son défi (décision 0082).
func TestRangDesDepots(t *testing.T) { // API.md §1.5, §2.12
	records := map[string]*Record{}
	at := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
	depot := func(motif string, mark byte, rang int64) string {
		op := Op{UID: "u", Motif: motif, At: at, Rang: rang}
		if motif != "ouverture" {
			op.Key = make([]byte, 32)
			op.Key[0] = mark
		}
		code, _ := Apply(records, op)
		return code
	}
	check := func(mark byte, depots int64, left int) {
		t.Helper()
		if r := records["u"]; r.Key[0] != mark || r.Depots != depots || r.Left != left {
			t.Fatalf("enregistrement : %+v", r)
		}
	}
	if depot("nouveau_pin", 9, 1) != "defi_invalide" || len(records) != 0 { // rang d'une autre grappe, enregistrement absent
		t.Fatal("rang 1 admis sans enregistrement")
	}
	if depot("nouveau_pin", 1, 0) != "" || depot("nouveau_pin", 2, 0) != "defi_invalide" || depot("redepot", 2, 0) != "defi_invalide" {
		t.Fatal("deux premiers dépôts concurrents admis")
	}
	check(1, 1, 10)
	Apply(records, Op{UID: "u", At: at}) // un essai et une ouverture ne changent pas le rang
	check(1, 1, 9)
	if depot("ouverture", 0, 0) != "" || depot("redepot", 3, 1) != "" || depot("nouveau_pin", 4, 1) != "defi_invalide" {
		t.Fatal("ouverture refusée ou dépôt périmé admis")
	}
	check(3, 2, 10)
	if depot("nouveau_pin", 5, 3) != "defi_invalide" || depot("nouveau_pin", 5, 2) != "" {
		t.Fatal("rang suivant")
	}
	check(5, 3, 10)
}
