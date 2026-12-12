package selfwatch

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// The diagnostic bundle: a zip that a person reads and attaches to a ticket, produced on demand and never sent. It holds no secret and no
// message: it is built from values that this package computed (the judged state of the sources, the errors of the collection scrubbed of
// their addresses, the resources) and from the configuration already reduced by the list of authorizations of the package config. The
// constructor has neither the source of a cluster, nor the database, nor the log of the process: it could not put a message in it.

// BundleFiles are the files of the bundle, in the order of the preview.
var BundleFiles = []string{"LISEZ-MOI.txt", "version.json", "configuration.yaml", "collecte.json", "erreurs.json", "base.json", "clusters.json", "droits.json"}

// ClusterFacts is what a cluster says of itself, for the file clusters.json.
type ClusterFacts struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Environment    string   `json:"environment,omitempty"`
	Sim            bool     `json:"sim,omitempty"`
	Started        bool     `json:"started"`
	Actions        bool     `json:"actions"`
	Kafka          string   `json:"kafka,omitempty"`
	Features       []string `json:"features,omitempty"`
	KRaft          bool     `json:"kraft"`
	Brokers        int      `json:"brokers"`
	Controllers    int      `json:"controllers"`
	Racks          int      `json:"racks"`
	Topics         int      `json:"topics"`
	Partitions     int      `json:"partitions"`
	Groups         int      `json:"groups"`
	ConnectVersion []string `json:"connect_versions,omitempty"`
	// Limits are the limits of the collection that the cluster says (reading incomplete, a source refused...): codes, no text of the cluster.
	Limits []string `json:"limits,omitempty"`
}

// BundleInput is everything the bundle is made of.
type BundleInput struct {
	Now       time.Time
	Version   string
	GoVersion string
	OS        string
	StartedAt int64
	AuthMode  string
	// Settings says which version of the settings is in force and where it comes from; Rescue, Assistant and Export say what is present.
	Settings  string
	Rescue    bool
	Assistant bool
	Export    bool
	// Config is the configuration in force as config.ForBundle gives it.
	Config   map[string]any
	Clusters []ClusterHealth
	Facts    []ClusterFacts
	Errors   []ErrorGroup
	Base     Resources
	// Rights is what the page of the rights of Koncierge says by cluster: the state of each function, the rights that are missing or unknown.
	// The principal of Koncierge is not in it.
	Rights []ClusterRights
	// Left lists the files that the person unchecked: they are not in the bundle, and the README says so.
	Left []string
}

// BundleFile is one file of the bundle.
type BundleFile struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Content []byte `json:"-"`
	Size    int    `json:"size"`
}

// Bundle is the bundle before it is zipped.
type Bundle struct {
	Name  string       `json:"name"`
	Files []BundleFile `json:"files"`
	Left  []string     `json:"left"`
}

// summaries say, in the preview, what each file holds.
var summaries = map[string]string{
	"LISEZ-MOI.txt":      "date, version, fichiers, éléments décochés, et ce qui reste en clair",
	"version.json":       "version, Go, système, démarrage, mode d’authentification, réglages en vigueur, mode réparation",
	"configuration.yaml": "la configuration en vigueur, secrets remplacés par « défini » ou « absent », adresses réduites, personnes comptées",
	"collecte.json":      "par cluster et par source : état, âge, rythme, dernière réussite, échecs, dernière erreur, brokers muets",
	"erreurs.json":       "les 200 dernières sortes d’erreurs de la collecte, adresses réduites à leur hôte",
	"base.json":          "tailles de la base, croissance sur 7 jours, volume, mémoire",
	"clusters.json":      "par cluster : version de Kafka, fonctions finalisées, KRaft, nombre de brokers, de contrôleurs et de racks",
	"droits.json":        "les fonctions de Koncierge et les droits que chacune demande ; par cluster, l’état de chaque fonction (complète, dégradée, fermée, inconnue) et les droits manquants ou inconnus",
}

// BuildBundle makes the files of the bundle from its input, except the ones that are left out.
func BuildBundle(in BundleInput) (*Bundle, error) {
	name := "koncierge-diagnostic-" + in.Now.UTC().Format("20060102-1504") + ".zip"
	b := &Bundle{Name: name, Left: slices.Clone(in.Left)}
	slices.Sort(b.Left)
	jsonOf := func(v any) ([]byte, error) { return json.MarshalIndent(v, "", "  ") }
	made := map[string]func() ([]byte, error){
		"version.json": func() ([]byte, error) {
			return jsonOf(map[string]any{
				"version": in.Version, "go": in.GoVersion, "os": in.OS, "started_at": in.StartedAt, "auth_mode": in.AuthMode,
				"settings": in.Settings, "rescue_mode": in.Rescue, "assistant": in.Assistant, "export": in.Export,
			})
		},
		"configuration.yaml": func() ([]byte, error) {
			head := "# configuration en vigueur, secrets remplacés par ‹défini› ou ‹absent›, adresses réduites à leur hôte, personnes comptées\n"
			if in.Settings != "" {
				head += "# réglages : " + strings.NewReplacer("\n", " ", "\r", " ").Replace(in.Settings) + "\n"
			}
			out, err := yaml.Marshal(in.Config)
			return append([]byte(head), out...), err
		},
		"collecte.json": func() ([]byte, error) {
			return jsonOf(map[string]any{"since_start": in.StartedAt, "clusters": in.Clusters})
		},
		"erreurs.json": func() ([]byte, error) {
			errs := in.Errors
			if errs == nil {
				errs = []ErrorGroup{}
			}
			return jsonOf(map[string]any{"since_start": in.StartedAt, "errors": errs})
		},
		"base.json":     func() ([]byte, error) { return jsonOf(in.Base) },
		"clusters.json": func() ([]byte, error) { return jsonOf(map[string]any{"clusters": in.Facts}) },
		"droits.json": func() ([]byte, error) {
			rs := in.Rights
			if rs == nil {
				rs = []ClusterRights{}
			}
			return jsonOf(map[string]any{"functions": Functions, "clusters": rs})
		},
	}
	for _, f := range BundleFiles {
		if f == "LISEZ-MOI.txt" || slices.Contains(in.Left, f) {
			continue
		}
		content, err := made[f]()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		b.Files = append(b.Files, BundleFile{Name: f, Summary: summaries[f], Content: content, Size: len(content)})
	}
	readme := readmeText(in, b)
	b.Files = append([]BundleFile{{Name: "LISEZ-MOI.txt", Summary: summaries["LISEZ-MOI.txt"], Content: []byte(readme), Size: len(readme)}}, b.Files...)
	return b, nil
}

// ClearText is what stays in clear in the bundle, in the words the preview and the README share.
const ClearText = "Restent en clair : les noms des clusters, les hôtes (brokers, agents, services), les noms des topics, des groupes et des connecteurs, " +
	"et les chemins des fichiers de la configuration (leur contenu n’est jamais lu). Les adresses des services sont réduites à leur schéma et à leur hôte, " +
	"les secrets sont dits « défini » ou « absent », les personnes (destinataires, super administrateurs, comptes) sont comptées. " +
	"Aucun message ni aucune clé ou valeur de message n’en fait partie."

func readmeText(in BundleInput, b *Bundle) string {
	var s strings.Builder
	fmt.Fprintf(&s, "Paquet de diagnostic de Koncierge\n=================================\n\nProduit le %s par Koncierge %s.\n", in.Now.UTC().Format(time.RFC3339), in.Version)
	s.WriteString("Produit à la demande, jamais envoyé : c’est à la personne qui le télécharge de le relire et de le joindre.\n\nFichiers :\n")
	for _, f := range b.Files {
		fmt.Fprintf(&s, "  - %s : %s\n", f.Name, f.Summary)
	}
	if len(b.Left) > 0 {
		s.WriteString("\nÉléments décochés, absents du paquet :\n")
		for _, f := range b.Left {
			fmt.Fprintf(&s, "  - %s\n", f)
		}
	}
	s.WriteString("\n" + ClearText + "\n")
	s.WriteString("\nSans secret ni donnée de message : la configuration est lue dans la structure décodée, par une liste d’autorisations ; les textes d’erreur ont leurs adresses réduites.\n")
	return s.String()
}

// Zip writes the bundle as a zip, files in order, dated by the bundle's own date.
func (b *Bundle) Zip(at time.Time) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range b.Files {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate, Modified: at})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.Content); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
