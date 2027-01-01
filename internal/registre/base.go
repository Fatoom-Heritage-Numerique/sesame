package registre

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Fatoom-Heritage-Numerique/sesame/internal/jcs"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/jetons"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/ports"
	"github.com/Fatoom-Heritage-Numerique/sesame/internal/primitives"
)

// State est l'état d'une ligne lue : absente, valide, ou rejetée (sig
// fausse, chemin qui n'est pas sa place, ou ecritLe à plus de Freshness de l'update_time, §6.3).
type State int

const (
	Absent State = iota
	Valid
	Rejected
)

// Freshness est l'écart admis entre ecritLe et update_time ; settle, l'âge
// exigé d'une ligne qu'un geste qui ferme réécrit : à cet âge, toute autre
// version que Sésame en a signée est périmée ; MaxWait, l'attente totale,
// deux fois settle et une marge : un second geste simultané aboutit ; maxSign,
// le temps admis entre ecritLe et l'envoi de la validation, qui prend elle-même
// 1 seconde au plus (ports.Base) : avec 2,5 secondes d'écart d'horloge, le tout
// tient sous Freshness (§6.2, §6.3 ; décision 0081).
const (
	Freshness = 5 * time.Second
	settle    = 2 * Freshness
	MaxWait   = 2*settle + 2*time.Second
	maxSign   = time.Second
)

// Steady est l'âge exigé d'un signalement que Sésame réécrit sans attendre
// (rappel, première réservation des lettres) : plus que MaxWait, les écarts
// d'horloge et la validation, si bien qu'il n'a pas pu être vu rejeté par une
// annulation encore en attente.
const Steady = 30 * time.Second

// MaxWaiting est le nombre de demandes d'une VM en attente ensemble (Close),
// et holderWaiting ce nombre par titulaire, compté à part pour les gestes
// Urgent, que MaxWaiting ne borne pas ; au-delà, ErrUnavailable aussitôt.
const (
	MaxWaiting    = 128
	holderWaiting = 2
)

// ErrUnavailable est une lecture ou une écriture impossible du registre,
// du bucket des marqueurs, de KMS (registre_indisponible, API.md §6).
var ErrUnavailable = errors.New("registre_indisponible")

// Line est une ligne lue et vérifiée ; Forged dit qu'elle est rejetée pour
// sa sig ou son chemin, et non pour sa seule fraîcheur ; Updated est son
// update_time.
type Line struct {
	Path    string
	Doc     jcs.Object
	State   State
	Forged  bool
	Updated time.Time
}

// Registre écrit et lit le registre d'une instance : chaque document écrit
// porte son chemin, ecritLe et sa sig par registre-sign, chaque écriture avance l'époque
// et la chaîne de chaine/tete ; chaque lecture vérifie sig et fraîcheur.
// Event reçoit les événements de borne (ligne_rejetee) ; lastEpoch est la
// dernière époque écrite par l'instance (contrôle anti-retour) ; ImageDigest,
// la version qui inscrit (Inscribed).
type Registre struct {
	Base        ports.Base
	KMS         ports.KMS
	Stockage    ports.Stockage
	Horloge     ports.Horloge
	Event       func(kind, resource string)
	OnReject    func(uid string) // ligne rejetée du titulaire uid
	ImageDigest string
	keys        [][]byte
	last        lastEpoch
	mu          sync.Mutex
	waiting     map[waiter]int // par titulaire
	total       int            // hors Urgent
}

type waiter struct {
	uid    string
	urgent bool
}

// enter compte une demande en attente, faux au-delà des plafonds ; leave la
// retire.
func (r *Registre) enter(k waiter) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.waiting[k] >= holderWaiting || !k.urgent && r.total >= MaxWaiting {
		return false
	}
	if r.waiting == nil {
		r.waiting = map[waiter]int{}
	}
	r.waiting[k]++
	if !k.urgent {
		r.total++
	}
	return true
}

func (r *Registre) leave(k waiter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.waiting[k]--; r.waiting[k] == 0 {
		delete(r.waiting, k)
	}
	if !k.urgent {
		r.total--
	}
}

// Load lit les clés publiques de toutes les versions activées de
// registre-sign (au démarrage seulement : une version ajoutée ensuite n'est
// acceptée qu'au démarrage suivant).
func (r *Registre) Load(ctx context.Context) error {
	keys, err := r.KMS.PublicKeys(ctx, ports.RegistreSign)
	if err != nil || len(keys) == 0 {
		return ErrUnavailable
	}
	for _, k := range keys {
		r.keys = append(r.keys, k)
	}
	return nil
}

// Masque rend les 8 premiers hexadécimaux de SHA-256(id) (§7).
func Masque(id string) string { return hex.EncodeToString(primitives.SHA256([]byte(id)))[:8] }

func (r *Registre) verify(d ports.Doc) Line {
	l := Line{Path: d.Path, Doc: d.Data, Updated: d.UpdateTime}
	if d.Data == nil {
		return l
	}
	l.State = Rejected
	le, _ := d.Data["ecritLe"].(string)
	t, err := primitives.ReadTime(le)
	l.Forged = d.Data["chemin"] != d.Path || !VerifyLine(d.Data, r.keys)
	if err == nil && d.UpdateTime.Sub(t).Abs() <= Freshness && !l.Forged {
		l.State = Valid
	} else {
		r.reject(d.Path)
	}
	return l
}

// reject publie et fait alerter le rejet d'une ligne d'un titulaire, ou de
// toute une collection au-delà de son plafond : titulaires/{uid}, ou
// titulaires/{uid}/<collection>, suivi ou non de l'identifiant.
func (r *Registre) reject(path string) {
	parts := strings.Split(path, "/")
	if parts[0] != "titulaires" || len(parts) < 2 || r.Event == nil {
		return
	}
	coll := parts[0]
	if len(parts) >= 3 {
		coll = parts[2]
	}
	r.Event("ligne_rejetee", Masque(parts[1])+"/"+coll)
	if r.OnReject != nil {
		r.OnReject(parts[1])
	}
}

// Read lit et vérifie un document hors écriture.
func (r *Registre) Read(ctx context.Context, path string) (Line, error) {
	var l Line
	err := r.Base.Transaction(ctx, func(tx ports.Tx) error {
		d, err := tx.Get(path)
		l = r.verify(d)
		return err
	})
	if err != nil {
		return Line{}, ErrUnavailable
	}
	return l, nil
}

// Writer est une écriture en cours : ses lectures vérifiées, puis les
// documents qu'elle écrit ; seen dit depuis quand une ligne qu'un geste ferme
// est vue rejetée, d'une reprise à l'autre, wait l'attente qu'il exige encore
// et uid son titulaire. Urgent marque un geste du titulaire qui arrête une
// transmission, signé par sa clé de vie : l'attente des autres ne le refuse pas.
// First marque la création de la ligne d'un titulaire, seule écriture de cette
// ligne que les objets « ligne inscrite » ne précèdent pas (décision 0083).
type Writer struct {
	tx   ports.Tx
	r    *Registre
	docs []Document
	seen map[string]time.Time
	wait time.Duration
	uid  string

	Urgent bool
	First  bool
	Now    time.Time
}

// Get lit et vérifie un document dans la transaction.
func (w *Writer) Get(path string) (Line, error) {
	d, err := w.tx.Get(path)
	if err != nil {
		return Line{}, ErrUnavailable
	}
	return w.r.verify(d), nil
}

// List lit et vérifie les documents d'une collection (ports.Tx.List) ; un
// plafond dépassé est publié comme un rejet et rend ports.ErrTooMany.
func (w *Writer) List(collection, field, after string, max int) ([]Line, error) {
	ds, err := w.tx.List(collection, field, after, max)
	if errors.Is(err, ports.ErrTooMany) {
		w.r.reject(collection)
		return nil, ports.ErrTooMany
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	ls := make([]Line, len(ds))
	for i, d := range ds {
		ls[i] = w.r.verify(d)
	}
	return ls, nil
}

// Put inscrit un document entier, écrit à la validation.
func (w *Writer) Put(path string, doc jcs.Object) { w.docs = append(w.docs, Document{path, doc}) }

// Close inscrit doc à la place de la ligne lue l, pour un geste qui ferme :
// l'écriture n'est validée que si l est en place depuis settle, d'après
// l'update_time, que seule la base attribue. Toute autre version de cette
// ligne a été écrite avant, donc périme avant. Une ligne rejetée compte
// au plus tard depuis que cette écriture la voit rejetée : la toucher sans
// cesse ne retient pas une annulation. Cela suppose qu'aucune autre écriture ne
// parte de cette ligne pendant l'attente, même remise un moment dans une
// version valide : celles qui n'attendent pas exigent une ligne en place depuis
// plus longtemps que MaxWait (Steady).
func (w *Writer) Close(l Line, doc jcs.Object) {
	since := l.Updated
	if l.State != Rejected {
		delete(w.seen, l.Path)
	} else {
		if _, ok := w.seen[l.Path]; !ok {
			w.seen[l.Path] = w.Now
		}
		if t := w.seen[l.Path]; since.After(t) {
			since = t
		}
	}
	if l.State != Absent {
		w.wait = max(w.wait, settle-w.Now.Sub(since))
		w.uid = strings.Split(l.Path+"/", "/")[1] // titulaires/{uid}[/…]
	}
	w.Put(l.Path, doc)
}

func (r *Registre) sign(ctx context.Context, path string, doc jcs.Object, now time.Time) error {
	delete(doc, "sig")
	doc["chemin"] = path
	doc["ecritLe"] = now.UTC().Format(primitives.TimeLayout)
	msg, err := LineMessage(doc)
	if err != nil {
		return err
	}
	der, err := r.KMS.Sign(ctx, ports.RegistreSign, msg)
	if err != nil {
		return err
	}
	raw, err := jetons.DERToRaw(der)
	if err != nil {
		return err
	}
	doc["sig"] = base64.RawURLEncoding.EncodeToString(raw)
	return nil
}

// Write exécute f dans une transaction, puis, si f a inscrit des documents,
// les date, les signe, avance l'époque et la chaîne et réécrit chaine/tete ;
// tout est recalculé à chaque reprise de la transaction (§6.2). Un geste qui
// ferme trop tôt (Close) attend hors transaction, puis tout est relu. Une erreur
// de f est rendue telle quelle ; toute autre panne est ErrUnavailable.
func (r *Registre) Write(ctx context.Context, f func(w *Writer) error) error {
	return r.WriteUntil(ctx, r.Horloge.Now().Add(MaxWait), f)
}

// WriteUntil est Write sans aucune attente au-delà de until, ni aucune
// validation au-delà après une attente, même si le réveil a tardé.
func (r *Registre) WriteUntil(ctx context.Context, until time.Time, f func(w *Writer) error) error {
	seen := map[string]time.Time{}
	var limit time.Time // until, une fois qu'il y a eu une attente
	for entered := false; ; {
		wait, k, err := r.write(ctx, seen, limit, f)
		if wait <= 0 {
			return err
		}
		if !entered {
			if !r.enter(k) {
				return ErrUnavailable
			}
			defer r.leave(k)
			entered, limit = true, until
		}
		if r.Horloge.Now().Add(wait).After(until) || r.Horloge.Sleep(ctx, wait) != nil {
			return ErrUnavailable
		}
	}
}

func (r *Registre) write(ctx context.Context, seen map[string]time.Time, limit time.Time, f func(w *Writer) error) (wait time.Duration, k waiter, err error) {
	var fErr error
	var epoch int64
	err = r.Base.Transaction(ctx, func(tx ports.Tx) error {
		fErr, wait = nil, 0
		d, err := tx.Get(Head)
		if err != nil {
			return err
		}
		prev := make([]byte, 32)
		epoch = 0
		if head := r.verify(d); head.State == Rejected {
			return ErrUnavailable
		} else if head.State == Valid {
			s, _ := head.Doc["empreinte"].(string)
			e, _ := head.Doc["epoque"].(float64)
			if prev, err = hex.DecodeString(s); err != nil || len(prev) != 32 {
				return ErrUnavailable
			}
			epoch = int64(e)
		}
		w := &Writer{tx: tx, r: r, seen: seen, Now: r.Horloge.Now()}
		if fErr = f(w); fErr != nil || len(w.docs) == 0 {
			return fErr
		}
		if wait, k = w.wait, (waiter{w.uid, w.Urgent}); wait > 0 {
			return nil // rien n'est écrit : à refaire après l'attente
		}
		if !w.First {
			for _, d := range w.docs {
				if err := r.inscribe(ctx, d); err != nil {
					return err
				}
			}
		}
		now := r.Horloge.Now() // ce qui précède ne compte pas dans maxSign
		for _, d := range w.docs {
			if err := r.sign(ctx, d.Path, d.Doc, now); err != nil {
				return err
			}
		}
		epoch++
		sum, err := Next(prev, Write{epoch, w.docs})
		if err != nil {
			return err
		}
		head := jcs.Object{"epoque": epoch, "empreinte": hex.EncodeToString(sum)}
		if err := r.sign(ctx, Head, head, now); err != nil {
			return err
		}
		if end := r.Horloge.Now(); end.Sub(now) > maxSign || !limit.IsZero() && end.After(limit) {
			return ErrUnavailable // validées trop tard, ces lignes seraient rejetées (§6.2), ou l'attente a trop duré
		}
		for _, d := range w.docs {
			tx.Set(d.Path, d.Doc)
		}
		tx.Set(Head, head)
		return nil
	})
	switch {
	case fErr != nil:
		return 0, k, fErr
	case err != nil:
		return 0, k, ErrUnavailable
	case wait <= 0:
		r.last.raise(epoch)
	}
	return wait, k, nil
}

// HeadEpoch lit l'époque de chaine/tete (0 sur un registre vide).
func (r *Registre) HeadEpoch(ctx context.Context) (int64, jcs.Object, error) {
	l, err := r.Read(ctx, Head)
	if err != nil || l.State == Rejected {
		return 0, nil, ErrUnavailable
	}
	e, _ := l.Doc["epoque"].(float64)
	return int64(e), l.Doc, nil
}

// Marker lit le marqueur d'inscription de l'uid (§6.2) : sa cleViePub, ou nil
// sans marqueur.
func (r *Registre) Marker(ctx context.Context, uid string) ([]byte, error) {
	b, err := r.Stockage.Read(ctx, ports.BucketInscrits, objectName("inscrits/", uid))
	if err != nil {
		return nil, ErrUnavailable
	}
	if b == nil {
		return nil, nil
	}
	v, err := jcs.ReadCanonical(b)
	o, _ := v.(jcs.Object)
	s, _ := o["cleViePub"].(string)
	pub, err2 := primitives.B64(s)
	if err != nil || err2 != nil || len(o) != 2 || o["v"] != 1.0 || len(pub) != 32 {
		return nil, ErrUnavailable
	}
	return pub, nil
}

func objectName(prefix, uid string) string {
	return prefix + hex.EncodeToString(primitives.SHA256([]byte(uid)))
}

// Inscription dit si la ligne d'un titulaire a été réécrite au moins une fois,
// et si la version en service l'a réécrite ou recréée (Here) ou seulement une
// autre (Before).
type Inscription int

const (
	Never Inscription = iota
	Before
	Here
)

// inscriptions rend les noms des objets « ligne inscrite » de l'uid : toutes
// versions, puis la version en service (§6.2, décision 0083).
func (r *Registre) inscriptions(uid string) [2]string {
	n := objectName("lignes/", uid)
	return [2]string{n, n + "/" + r.ImageDigest}
}

// Inscribed lit les objets « ligne inscrite » de l'uid.
func (r *Registre) Inscribed(ctx context.Context, uid string) (found Inscription, err error) {
	for i, n := range r.inscriptions(uid) {
		b, err := r.Stockage.Read(ctx, ports.BucketInscrits, n)
		if err != nil {
			return Never, ErrUnavailable
		}
		if b != nil {
			found = Inscription(i + 1)
		}
	}
	return found, nil
}

// Inscribe crée les objets « ligne inscrite » manquants de l'uid, celui de la
// version d'abord : l'objet commun seul ferait croire à une autre version.
func (r *Registre) Inscribe(ctx context.Context, uid string) error {
	names := r.inscriptions(uid)
	for _, n := range []string{names[1], names[0]} {
		if err := r.Stockage.Create(ctx, ports.BucketInscrits, n, []byte(`{"v":1}`)); err != nil && !errors.Is(err, ports.ErrExists) {
			return ErrUnavailable
		}
	}
	return nil
}

// inscribe crée ces objets avant la première réécriture de la ligne d'un
// titulaire par cette version, et marque la ligne ; sans eux, rien n'est écrit.
func (r *Registre) inscribe(ctx context.Context, d Document) error {
	uid, ok := strings.CutPrefix(d.Path, "titulaires/")
	if !ok || strings.Contains(uid, "/") || d.Doc["inscrite"] == r.ImageDigest {
		return nil
	}
	if err := r.Inscribe(ctx, uid); err != nil {
		return err
	}
	d.Doc["inscrite"] = r.ImageDigest
	return nil
}

// CreateMarker crée le marqueur d'un premier enrôlement, en création seule ;
// un marqueur déjà là doit porter la même cleViePub.
func (r *Registre) CreateMarker(ctx context.Context, uid string, pub []byte) error {
	b, _ := jcs.Marshal(jcs.Object{"v": 1, "cleViePub": primitives.B64Encode(pub)})
	err := r.Stockage.Create(ctx, ports.BucketInscrits, objectName("inscrits/", uid), b)
	if errors.Is(err, ports.ErrExists) {
		if got, err := r.Marker(ctx, uid); err == nil && primitives.Equal(got, pub) {
			return nil
		}
	}
	if err != nil {
		return ErrUnavailable
	}
	return nil
}
