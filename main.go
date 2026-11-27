package main

import (
	"archive/zip"
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

//go:embed web
var webFS embed.FS

// ---------------------------------------------------------------------------
// Configuration
// ---------------------------------------------------------------------------

type Config struct {
	Port              string
	DataDir           string
	AppURL            string
	AdminUser         string
	AdminPass         string
	SessionSecret     string
	GeminiAPIKey      string
	GeminiImageModel  string
	OpenAIAPIKey      string
	OpenAIImageModel  string
	WhatsAppAPIURL    string
	WhatsAppAPIKey    string
	WhatsAppInstance  string
	DefaultIssuerName string
}

func loadConfig() Config {
	port := envOr("PORT", "8080")
	dataDir := envOr("DATA_DIR", "/data")
	appURL := strings.TrimRight(envOr("APP_URL", "https://cert.vpsconexao.org"), "/")
	adminUser := envOr("ADMIN_USER", "admin")
	adminPass := envOr("ADMIN_PASS", "admin123")
	secret := os.Getenv("SESSION_SECRET")
	if secret == "" {
		secret = sha256Hex("studio-cert-secret|" + adminUser + "|" + adminPass)
	}
	return Config{
		Port:              port,
		DataDir:           dataDir,
		AppURL:            appURL,
		AdminUser:         adminUser,
		AdminPass:         adminPass,
		SessionSecret:     secret,
		GeminiAPIKey:      strings.TrimSpace(os.Getenv("GEMINI_API_KEY")),
		GeminiImageModel:  envOr("GEMINI_IMAGE_MODEL", "imagen-3.0-generate-002"),
		OpenAIAPIKey:      strings.TrimSpace(os.Getenv("OPENAI_API_KEY")),
		OpenAIImageModel:  envOr("OPENAI_IMAGE_MODEL", "gpt-image-1"),
		WhatsAppAPIURL:    strings.TrimRight(strings.TrimSpace(os.Getenv("WHATSAPP_API_URL")), "/"),
		WhatsAppAPIKey:    strings.TrimSpace(os.Getenv("WHATSAPP_API_KEY")),
		WhatsAppInstance:  strings.TrimSpace(os.Getenv("WHATSAPP_INSTANCE")),
		DefaultIssuerName: envOr("DEFAULT_ISSUER_NAME", "Conexão Implantes"),
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// ---------------------------------------------------------------------------
// Data Models
// ---------------------------------------------------------------------------

type User struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	DisplayName  string    `json:"display_name"`
	PasswordHash string    `json:"password_hash"`
	Role         string    `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
}

type Asset struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	Source    string    `json:"source"`
	MimeType  string    `json:"mime_type"`
	Filename  string    `json:"filename"`
	Prompt    string    `json:"prompt,omitempty"`
	Tags      []string  `json:"tags,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Signer struct {
	Name        string `json:"name"`
	Credentials string `json:"credentials"`
	ImageURL    string `json:"image_url,omitempty"`
}

type CustomVar struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type FreeElement struct {
	ID         string  `json:"id"`
	Type       string  `json:"type"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	W          float64 `json:"w"`
	H          float64 `json:"h"`
	Text       string  `json:"text,omitempty"`
	FontFamily string  `json:"font_family,omitempty"`
	FontSize   float64 `json:"font_size,omitempty"`
	FontWeight string  `json:"font_weight,omitempty"`
	Color      string  `json:"color,omitempty"`
	Align      string  `json:"align,omitempty"`
	ImageURL   string  `json:"image_url,omitempty"`
	SubText    string  `json:"sub_text,omitempty"`
}

type CertDesign struct {
	Mode              string        `json:"mode"`
	BackgroundID      string        `json:"background_id"`
	BackgroundURL     string        `json:"background_url,omitempty"`
	AccentColor       string        `json:"accent_color"`
	TextColor         string        `json:"text_color"`
	TitleFont         string        `json:"title_font"`
	BodyFont          string        `json:"body_font"`
	IssuerName        string        `json:"issuer_name"`
	IssuerLogoURL     string        `json:"issuer_logo_url,omitempty"`
	IssuerLogoScale   float64       `json:"issuer_logo_scale"`
	SupporterLogos    []string      `json:"supporter_logos,omitempty"`
	Headline          string        `json:"headline"`
	IntroText         string        `json:"intro_text"`
	BodyTemplate      string        `json:"body_template"`
	CourseTitle       string        `json:"course_title"`
	CourseModality    string        `json:"course_modality"`
	Workload          string        `json:"workload"`
	CourseDates       string        `json:"course_dates"`
	LocationDate      string        `json:"location_date"`
	Signers           []Signer      `json:"signers"`
	ShowQRCode        bool          `json:"show_qr_code"`
	AuthFooterMode    string        `json:"auth_footer_mode"`
	PaperWidthMM      float64       `json:"paper_width_mm"`
	PaperHeightMM     float64       `json:"paper_height_mm"`
	PrintDPI          int           `json:"print_dpi"`
	BleedMM           float64       `json:"bleed_mm"`
	CropMarks         bool          `json:"crop_marks"`
	ColorBars         bool          `json:"color_bars"`
	CustomVars        []CustomVar   `json:"custom_vars,omitempty"`
	FreeElements      []FreeElement `json:"free_elements,omitempty"`
}

type Template struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Design    CertDesign `json:"design"`
	CreatedAt time.Time  `json:"created_at"`
}

type Batch struct {
	ID               string     `json:"id"`
	ShareToken       string     `json:"share_token"`
	Name             string     `json:"name"`
	ReferenceDateISO string     `json:"reference_date_iso"`
	IssuerName       string     `json:"issuer_name"`
	CourseTitle      string     `json:"course_title"`
	CourseModality   string     `json:"course_modality"`
	Workload         string     `json:"workload"`
	CourseDates      string     `json:"course_dates"`
	InstructorName   string     `json:"instructor_name"`
	Design           CertDesign `json:"design"`
	AllowPublicPDF   bool       `json:"allow_public_pdf"`
	CreatedAt        time.Time  `json:"created_at"`
	CreatedBy        string     `json:"created_by"`
	NormalZipToken   string     `json:"normal_zip_token,omitempty"`
	PrintZipToken    string     `json:"print_zip_token,omitempty"`
	NormalZipName    string     `json:"normal_zip_name,omitempty"`
	PrintZipName     string     `json:"print_zip_name,omitempty"`
}

type Certificate struct {
	ID             string     `json:"id"`
	BatchID        string     `json:"batch_id"`
	Code           string     `json:"code"`
	SHA256         string     `json:"sha256"`
	RecipientName  string     `json:"recipient_name"`
	RecipientDoc   string     `json:"recipient_doc,omitempty"`
	RecipientPhone string     `json:"recipient_phone,omitempty"`
	Workload       string     `json:"workload"`
	Notes          string     `json:"notes,omitempty"`
	Status         string     `json:"status"`
	RevokedReason  string     `json:"revoked_reason,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	IssuedAt       time.Time  `json:"issued_at"`
	Views          int        `json:"views"`
	Downloads      int        `json:"downloads"`
	Validations    int        `json:"validations"`
	LastAccessAt   *time.Time `json:"last_access_at,omitempty"`
	WhatsAppSentAt *time.Time `json:"whatsapp_sent_at,omitempty"`
	WhatsAppPhone  string     `json:"whatsapp_phone,omitempty"`
}

type ExportLink struct {
	Token     string    `json:"token"`
	BatchID   string    `json:"batch_id"`
	Kind      string    `json:"kind"`
	Filename  string    `json:"filename"`
	FilePath  string    `json:"file_path"`
	CreatedAt time.Time `json:"created_at"`
}


type ProofOption struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	BackgroundID  string `json:"background_id,omitempty"`
	BackgroundURL string `json:"background_url,omitempty"`
	Rejected      bool   `json:"rejected"`
}

type Proof struct {
	ID               string        `json:"id"`
	Token            string        `json:"token"`
	BatchName        string        `json:"batch_name"`
	ReferenceDateISO string        `json:"reference_date_iso"`
	AllowPublicPDF   bool          `json:"allow_public_pdf"`
	ApproverNameHint string        `json:"approver_name_hint,omitempty"`
	ApproverPhone    string        `json:"approver_phone,omitempty"`
	Design           CertDesign    `json:"design"`
	Recipients       []ParsedRow   `json:"recipients"`
	Options          []ProofOption `json:"options"`
	Status           string        `json:"status"` // "pending", "approved", "rejected_all", "produced"
	ApprovedOptionID string        `json:"approved_option_id,omitempty"`
	ApprovedBy       string        `json:"approved_by,omitempty"`
	ApprovedAt       *time.Time    `json:"approved_at,omitempty"`
	SentAt           *time.Time    `json:"sent_at,omitempty"`
	ApprovalSHA256   string        `json:"approval_sha256,omitempty"`
	CommentOptionID  string        `json:"comment_option_id,omitempty"`
	CommentText      string        `json:"comment_text,omitempty"`
	CommentBy        string        `json:"comment_by,omitempty"`
	CommentAt        *time.Time    `json:"comment_at,omitempty"`
	ProducedBatchID  string        `json:"produced_batch_id,omitempty"`
	CreatedAt        time.Time     `json:"created_at"`
	CreatedBy        string        `json:"created_by"`
}


type StudioDraft struct {
	BatchName        string      `json:"batch_name"`
	ReferenceDateISO string      `json:"reference_date_iso"`
	AllowPublicPDF   bool        `json:"allow_public_pdf"`
	Design           CertDesign  `json:"design"`
	Recipients       []ParsedRow `json:"recipients"`
	UpdatedAt        time.Time   `json:"updated_at"`
}

type Database struct {
	Users        []User        `json:"users"`
	Assets       []Asset       `json:"assets"`
	Templates    []Template    `json:"templates"`
	Batches      []Batch       `json:"batches"`
	Certificates []Certificate `json:"certificates"`
	Exports      []ExportLink  `json:"exports"`
	Proofs       []Proof       `json:"proofs"`
	Draft        *StudioDraft  `json:"draft,omitempty"`
}

// ---------------------------------------------------------------------------
// Atomic JSON Store
// ---------------------------------------------------------------------------

type Store struct {
	mu       sync.RWMutex
	dbPath   string
	assetDir string
	expDir   string
	data     Database
	cfg      Config
}

func newStore(cfg Config) (*Store, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return nil, err
	}
	assetDir := filepath.Join(cfg.DataDir, "assets")
	expDir := filepath.Join(cfg.DataDir, "exports")
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(expDir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{dbPath: filepath.Join(cfg.DataDir, "db.json"), assetDir: assetDir, expDir: expDir, cfg: cfg}
	if raw, err := os.ReadFile(s.dbPath); err == nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, fmt.Errorf("erro ao ler db.json: %w", err)
		}
	}
	s.ensureAdminAndSeed()
	// Ensure legacy batches have a ShareToken
	for i := range s.data.Batches {
		if s.data.Batches[i].ShareToken == "" {
			s.data.Batches[i].ShareToken = newLongToken("t")
		}
	}
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.dbPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.dbPath)
}

func (s *Store) ensureAdminAndSeed() {
	hasAdmin := false
	for _, u := range s.data.Users {
		if strings.EqualFold(u.Username, s.cfg.AdminUser) {
			hasAdmin = true
			break
		}
	}
	if !hasAdmin {
		s.data.Users = append(s.data.Users, User{
			ID:           newID("usr"),
			Username:     s.cfg.AdminUser,
			DisplayName:  "Administrador",
			PasswordHash: hashPassword(s.cfg.AdminPass, s.cfg.SessionSecret),
			Role:         "admin",
			CreatedAt:    time.Now(),
		})
	}

	if len(s.data.Batches) == 0 {
		now := time.Now()
		batchID := newID("turma")
		design := CertDesign{
			Mode:            "fixed",
			BackgroundID:    "builtin-01",
			AccentColor:     "#1E293B",
			TextColor:       "#18181B",
			TitleFont:       "Playfair Display",
			BodyFont:        "Inter",
			IssuerName:      "Conexão Implantes",
			IssuerLogoScale: 1.0,
			Headline:        "CERTIFICADO",
			IntroText:       "Certificamos que",
			BodyTemplate:    "participou do curso {{curso}} ({{modalidade}}), realizado nos dias {{datas}}, com carga horária total de {{carga_horaria}}.",
			CourseTitle:     "Credenciamento em Reabilitação Oral com Implantes Zigomáticos e Pterigoideos",
			CourseModality:  "Teórico - Demonstrativo - Workshop",
			Workload:        "16 horas / aula",
			CourseDates:     "10 e 11 de Dezembro de 2026",
			LocationDate:    "Brasil, 11 de Dezembro de 2026",
			Signers: []Signer{
				{Name: "Dr. Alexander Salvoni", Credentials: "DDS, MSc, PhD • Professor"},
				{Name: "Conexão Implantes", Credentials: "Coordenação Científica"},
			},
			ShowQRCode:     true,
			AuthFooterMode: "qrcode",
			PaperWidthMM:   297,
			PaperHeightMM:  210,
			PrintDPI:       300,
			BleedMM:        3,
			CropMarks:      true,
			ColorBars:      true,
		}

		batch := Batch{
			ID:               batchID,
			ShareToken:       newLongToken("t"),
			Name:             "Credenciamento Implantes Zigomáticos e Pterigoideos - Dr. Salvoni",
			ReferenceDateISO: "2026-12-10",
			IssuerName:       "Conexão Implantes",
			CourseTitle:      design.CourseTitle,
			CourseModality:   design.CourseModality,
			Workload:         design.Workload,
			CourseDates:      design.CourseDates,
			InstructorName:   "Dr. Alexander Salvoni (DDS, MSc, PhD)",
			Design:           design,
			AllowPublicPDF:   true,
			CreatedAt:        now,
			CreatedBy:        s.cfg.AdminUser,
		}
		s.data.Batches = append(s.data.Batches, batch)

		students := []string{
			"Amanda Citelli Plantier Ricardo",
			"Renata Quiarim Zarza Perrone",
			"Sara Padovani Carozzi",
			"Alisson Cauê Gualberto de Resende",
			"Thamara Euzébio Fernandes",
			"Thaynara Couto de Souza",
			"Victor Pereira Fernandes",
			"Thiago Simão de Miranda",
			"Luiz Gustavo Machado Anderson",
			"Filipe Neves de A. Freitas",
			"Felipe Correia de Freitas",
		}
		for _, name := range students {
			code := generateCertCode("CI", 2026)
			cert := Certificate{
				ID:            newID("cert"),
				BatchID:       batchID,
				Code:          code,
				RecipientName: name,
				Workload:      batch.Workload,
				Status:        "valid",
				IssuedAt:      now,
			}
			cert.SHA256 = computeCertHash(batch, cert)
			s.data.Certificates = append(s.data.Certificates, cert)
		}

		if len(s.data.Templates) == 0 {
			s.data.Templates = append(s.data.Templates, Template{
				ID:        newID("tpl"),
				Name:      "Credenciamento Odontológico — Conexão Implantes",
				Design:    design,
				CreatedAt: now,
			})
		}
	}
}

// ---------------------------------------------------------------------------
// Crypto, Auth & Utility Helpers
// ---------------------------------------------------------------------------

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func hashPassword(pass, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("pw:" + pass))
	return hex.EncodeToString(mac.Sum(nil))
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func newLongToken(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func generateCertCode(prefix string, year int) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	h := strings.ToUpper(hex.EncodeToString(b))
	return fmt.Sprintf("%s-%d-%s-%s", prefix, year, h[:4], h[4:8])
}

func computeCertHash(b Batch, c Certificate) string {
	payload := strings.Join([]string{
		c.Code,
		strings.TrimSpace(c.RecipientName),
		strings.TrimSpace(c.RecipientDoc),
		strings.TrimSpace(b.IssuerName),
		strings.TrimSpace(b.CourseTitle),
		strings.TrimSpace(b.CourseModality),
		strings.TrimSpace(c.Workload),
		strings.TrimSpace(b.CourseDates),
		strings.TrimSpace(b.InstructorName),
		c.IssuedAt.UTC().Format(time.RFC3339),
	}, "|")
	return sha256Hex(payload)
}

const sessionCookieName = "studio_cert_session"

func signSession(username, secret string) string {
	exp := time.Now().Add(30 * 24 * time.Hour).Unix()
	payload := fmt.Sprintf("%s|%d", username, exp)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	return base64.RawURLEncoding.EncodeToString([]byte(payload + "|" + sig))
}

func verifySession(token, secret string) (string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return "", false
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 {
		return "", false
	}
	username, expStr, sig := parts[0], parts[1], parts[2]
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return "", false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(username + "|" + expStr))
	expected := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return "", false
	}
	return username, true
}

func sanitizeFilename(name string) string {
	repl := strings.NewReplacer(
		"á", "a", "à", "a", "ã", "a", "â", "a", "ä", "a",
		"Á", "A", "À", "A", "Ã", "A", "Â", "A", "Ä", "A",
		"é", "e", "è", "e", "ê", "e", "ë", "e",
		"É", "E", "È", "E", "Ê", "E", "Ë", "E",
		"í", "i", "ì", "i", "î", "i", "ï", "i",
		"Í", "I", "Ì", "I", "Î", "I", "Ï", "I",
		"ó", "o", "ò", "o", "õ", "o", "ô", "o", "ö", "o",
		"Ó", "O", "Ò", "O", "Õ", "O", "Ô", "O", "Ö", "O",
		"ú", "u", "ù", "u", "û", "u", "ü", "u",
		"Ú", "U", "Ù", "U", "Û", "U", "Ü", "U",
		"ç", "c", "Ç", "C", "ñ", "n", "Ñ", "N",
	)
	s := repl.Replace(strings.TrimSpace(name))
	var b strings.Builder
	lastUnderscore := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
			lastUnderscore = false
		} else if !lastUnderscore {
			b.WriteRune('_')
			lastUnderscore = true
		}
	}
	res := strings.Trim(b.String(), "_")
	if res == "" {
		return "Turma"
	}
	if len(res) > 70 {
		res = strings.TrimRight(res[:70], "_")
	}
	return res
}

func buildBatchZipName(b Batch, kind string) string {
	dateISO := strings.TrimSpace(b.ReferenceDateISO)
	if len(dateISO) != 10 {
		dateISO = b.CreatedAt.Format("2006-01-02")
	}
	suffix := "Normal"
	if kind == "print" {
		suffix = "Impressao"
	}
	return fmt.Sprintf("%s_%s_%s.zip", dateISO, sanitizeFilename(b.Name), suffix)
}

func smartTitleCasePT(input string) string {
	lowerWords := map[string]bool{"de": true, "da": true, "do": true, "das": true, "dos": true, "e": true}
	words := strings.Fields(input)
	for i, w := range words {
		lw := strings.ToLower(w)
		if i > 0 && lowerWords[lw] {
			words[i] = lw
			continue
		}
		runes := []rune(lw)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
			words[i] = string(runes)
		}
	}
	return strings.Join(words, " ")
}

// ---------------------------------------------------------------------------
// Bulk Import Parsers (Text, CSV, XLSX - Zero Dependencies)
// ---------------------------------------------------------------------------

type ParsedRow struct {
	Name     string `json:"name"`
	Doc      string `json:"doc,omitempty"`
	Phone    string `json:"phone,omitempty"`
	Workload string `json:"workload,omitempty"`
	Notes    string `json:"notes,omitempty"`
}

var bulletPrefixRe = regexp.MustCompile(`^[\s·•\-\*–—]+|^\s*\d+[\.\)\-]\s*`)

func parsePlainTextList(text string, normalizeCase bool) []ParsedRow {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var rows []ParsedRow
	seen := map[string]bool{}
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		line = strings.TrimSpace(bulletPrefixRe.ReplaceAllString(line, ""))
		if line == "" {
			continue
		}
		parts := strings.Split(line, ";")
		if len(parts) == 1 && strings.Contains(line, "\t") {
			parts = strings.Split(line, "\t")
		}
		name := strings.TrimSpace(parts[0])
		if name == "" {
			continue
		}
		if normalizeCase {
			name = smartTitleCasePT(name)
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		row := ParsedRow{Name: name}
		if len(parts) > 1 {
			row.Doc = strings.TrimSpace(parts[1])
		}
		if len(parts) > 2 {
			row.Phone = strings.TrimSpace(parts[2])
		}
		if len(parts) > 3 {
			row.Workload = strings.TrimSpace(parts[3])
		}
		rows = append(rows, row)
	}
	return rows
}

func parseCSVBytes(raw []byte, normalizeCase bool) ([]ParsedRow, error) {
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	text := string(raw)
	firstLine := text
	if idx := strings.IndexByte(text, '\n'); idx >= 0 {
		firstLine = text[:idx]
	}
	comma := ','
	if strings.Count(firstLine, ";") > strings.Count(firstLine, ",") {
		comma = ';'
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = comma
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	return recordsToParsedRows(records, normalizeCase), nil
}

type xlsxSharedStrings struct {
	Items []struct {
		T string `xml:"t"`
		R []struct {
			T string `xml:"t"`
		} `xml:"r"`
	} `xml:"si"`
}

type xlsxWorksheet struct {
	Rows []struct {
		Cells []struct {
			Ref   string `xml:"r,attr"`
			Type  string `xml:"t,attr"`
			Value string `xml:"v"`
			IS    struct {
				T string `xml:"t"`
			} `xml:"is"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
}

func colLettersToIndex(ref string) int {
	col := 0
	for _, r := range ref {
		if r >= 'A' && r <= 'Z' {
			col = col*26 + int(r-'A'+1)
		} else if r >= 'a' && r <= 'z' {
			col = col*26 + int(r-'a'+1)
		} else {
			break
		}
	}
	if col > 0 {
		return col - 1
	}
	return 0
}

func parseXLSXBytes(raw []byte, normalizeCase bool) ([]ParsedRow, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("arquivo XLSX inválido: %w", err)
	}
	var shared []string
	var sheetData []byte
	for _, f := range zr.File {
		name := strings.ToLower(f.Name)
		if name == "xl/sharedstrings.xml" {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			b, _ := io.ReadAll(rc)
			_ = rc.Close()
			var ss xlsxSharedStrings
			if xml.Unmarshal(b, &ss) == nil {
				for _, item := range ss.Items {
					if item.T != "" {
						shared = append(shared, item.T)
					} else {
						var sb strings.Builder
						for _, run := range item.R {
							sb.WriteString(run.T)
						}
						shared = append(shared, sb.String())
					}
				}
			}
		} else if sheetData == nil && strings.HasPrefix(name, "xl/worksheets/sheet") && strings.HasSuffix(name, ".xml") {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			sheetData, _ = io.ReadAll(rc)
			_ = rc.Close()
		}
	}
	if len(sheetData) == 0 {
		return nil, errors.New("nenhuma planilha encontrada no arquivo XLSX")
	}
	var ws xlsxWorksheet
	if err := xml.Unmarshal(sheetData, &ws); err != nil {
		return nil, fmt.Errorf("erro ao ler XML do XLSX: %w", err)
	}
	var records [][]string
	for _, row := range ws.Rows {
		maxCol := 0
		vals := map[int]string{}
		for idx, cell := range row.Cells {
			col := idx
			if cell.Ref != "" {
				col = colLettersToIndex(cell.Ref)
			}
			if col > maxCol {
				maxCol = col
			}
			var v string
			switch cell.Type {
			case "s":
				if si, err := strconv.Atoi(strings.TrimSpace(cell.Value)); err == nil && si >= 0 && si < len(shared) {
					v = shared[si]
				}
			case "inlineStr":
				v = cell.IS.T
			default:
				v = cell.Value
			}
			vals[col] = strings.TrimSpace(v)
		}
		rec := make([]string, maxCol+1)
		for c, v := range vals {
			rec[c] = v
		}
		records = append(records, rec)
	}
	return recordsToParsedRows(records, normalizeCase), nil
}

func recordsToParsedRows(records [][]string, normalizeCase bool) []ParsedRow {
	if len(records) == 0 {
		return nil
	}
	nameCol, docCol, phoneCol, workCol, notesCol := 0, -1, -1, -1, -1
	startIdx := 0
	first := records[0]
	isHeader := false
	for i, h := range first {
		hl := strings.ToLower(strings.TrimSpace(h))
		if strings.Contains(hl, "nome") || strings.Contains(hl, "aluno") || strings.Contains(hl, "participante") || hl == "name" {
			nameCol = i
			isHeader = true
		} else if strings.Contains(hl, "cpf") || strings.Contains(hl, "cro") || strings.Contains(hl, "doc") {
			docCol = i
			isHeader = true
		} else if strings.Contains(hl, "whats") || strings.Contains(hl, "tel") || strings.Contains(hl, "cel") || strings.Contains(hl, "fone") {
			phoneCol = i
			isHeader = true
		} else if strings.Contains(hl, "carga") || strings.Contains(hl, "hora") {
			workCol = i
			isHeader = true
		} else if strings.Contains(hl, "obs") || strings.Contains(hl, "nota") {
			notesCol = i
			isHeader = true
		}
	}
	if isHeader {
		startIdx = 1
	} else {
		if len(first) > 1 {
			docCol = 1
		}
		if len(first) > 2 {
			phoneCol = 2
		}
		if len(first) > 3 {
			workCol = 3
		}
	}
	var rows []ParsedRow
	seen := map[string]bool{}
	for i := startIdx; i < len(records); i++ {
		rec := records[i]
		if nameCol >= len(rec) {
			continue
		}
		name := strings.TrimSpace(bulletPrefixRe.ReplaceAllString(rec[nameCol], ""))
		if name == "" {
			continue
		}
		if normalizeCase {
			name = smartTitleCasePT(name)
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		row := ParsedRow{Name: name}
		if docCol >= 0 && docCol < len(rec) {
			row.Doc = strings.TrimSpace(rec[docCol])
		}
		if phoneCol >= 0 && phoneCol < len(rec) {
			row.Phone = strings.TrimSpace(rec[phoneCol])
		}
		if workCol >= 0 && workCol < len(rec) {
			row.Workload = strings.TrimSpace(rec[workCol])
		}
		if notesCol >= 0 && notesCol < len(rec) {
			row.Notes = strings.TrimSpace(rec[notesCol])
		}
		rows = append(rows, row)
	}
	return rows
}

// ---------------------------------------------------------------------------
// Native Pure-Go Prepress PDF Builder (Custom Paper Size, Bleed, CropMarks, ColorBar)
// ---------------------------------------------------------------------------

const mmToPt = 72.0 / 25.4

type PDFPageInput struct {
	JPEGBytes     []byte
	WidthPx       int
	HeightPx      int
	PaperWidthMM  float64
	PaperHeightMM float64
	BleedMM       float64
	CropMarks     bool
	ColorBars     bool
}

func jpegDimensions(b []byte) (int, int, error) {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 0, 0, errors.New("dados JPEG inválidos")
	}
	i := 2
	for i+4 < len(b) {
		if b[i] != 0xFF {
			i++
			continue
		}
		marker := b[i+1]
		i += 2
		if marker == 0xD9 || marker == 0xDA {
			break
		}
		if i+2 > len(b) {
			break
		}
		segLen := int(b[i])<<8 | int(b[i+1])
		if segLen < 2 || i+segLen > len(b) {
			break
		}
		if marker == 0xC0 || marker == 0xC1 || marker == 0xC2 {
			if i+7 < len(b) {
				h := int(b[i+3])<<8 | int(b[i+4])
				w := int(b[i+5])<<8 | int(b[i+6])
				return w, h, nil
			}
		}
		i += segLen
	}
	return 0, 0, errors.New("não foi possível ler dimensões do JPEG")
}

func buildProfessionalPDF(pages []PDFPageInput, title, author string) ([]byte, error) {
	if len(pages) == 0 {
		return nil, errors.New("nenhuma página fornecida para o PDF")
	}
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := []int{0}
	addObj := func(content []byte) int {
		id := len(offsets)
		offsets = append(offsets, buf.Len())
		buf.WriteString(fmt.Sprintf("%d 0 obj\n", id))
		buf.Write(content)
		if !bytes.HasSuffix(content, []byte("\n")) {
			buf.WriteByte('\n')
		}
		buf.WriteString("endobj\n")
		return id
	}

	addObj([]byte("<< /Type /Catalog /Pages 2 0 R >>"))
	var kids strings.Builder
	for i := range pages {
		kids.WriteString(fmt.Sprintf("%d 0 R ", 6+i*3))
	}
	addObj([]byte(fmt.Sprintf("<< /Type /Pages /Kids [ %s] /Count %d >>", kids.String(), len(pages))))
	addObj([]byte(fmt.Sprintf("<< /Title (%s) /Author (%s) /Creator (Studio Cert - Conexao Implantes) /Producer (Studio Cert Pure-Go Prepress PDF Engine) >>", pdfEscapeString(title), pdfEscapeString(author))))

	colorSwatches := [][3]float64{
		{0.00, 0.68, 0.94}, {0.93, 0.00, 0.55}, {1.00, 0.95, 0.00}, {0.14, 0.12, 0.13},
		{0.93, 0.11, 0.14}, {0.00, 0.65, 0.32}, {0.18, 0.19, 0.57}, {0.50, 0.84, 0.97},
		{0.96, 0.56, 0.76}, {1.00, 0.97, 0.55}, {0.90, 0.90, 0.90}, {0.75, 0.75, 0.75},
		{0.50, 0.50, 0.50}, {0.25, 0.25, 0.25}, {0.05, 0.05, 0.05},
	}

	for _, p := range pages {
		wPx, hPx := p.WidthPx, p.HeightPx
		if wPx <= 0 || hPx <= 0 {
			var err error
			wPx, hPx, err = jpegDimensions(p.JPEGBytes)
			if err != nil {
				return nil, err
			}
		}
		trimWmm := p.PaperWidthMM
		trimHmm := p.PaperHeightMM
		if trimWmm <= 0 {
			trimWmm = 297.0
		}
		if trimHmm <= 0 {
			trimHmm = 210.0
		}

		bleedMM := p.BleedMM
		if bleedMM < 0 {
			bleedMM = 0
		}
		slugSideMM := 0.0
		slugTopMM := 0.0
		if bleedMM > 0 && (p.CropMarks || p.ColorBars) {
			slugSideMM = 8.0
			slugTopMM = 11.0
		}

		bleedWmm := trimWmm + 2*bleedMM
		bleedHmm := trimHmm + 2*bleedMM
		mediaWmm := bleedWmm + 2*slugSideMM
		mediaHmm := bleedHmm + slugSideMM + slugTopMM

		mediaW := mediaWmm * mmToPt
		mediaH := mediaHmm * mmToPt
		bleedX0 := slugSideMM * mmToPt
		bleedY0 := slugSideMM * mmToPt
		bleedX1 := (slugSideMM + bleedWmm) * mmToPt
		bleedY1 := (slugSideMM + bleedHmm) * mmToPt
		trimX0 := (slugSideMM + bleedMM) * mmToPt
		trimY0 := (slugSideMM + bleedMM) * mmToPt
		trimX1 := (slugSideMM + bleedMM + trimWmm) * mmToPt
		trimY1 := (slugSideMM + bleedMM + trimHmm) * mmToPt

		var imgObj bytes.Buffer
		imgObj.WriteString(fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n",
			wPx, hPx, len(p.JPEGBytes)))
		imgObj.Write(p.JPEGBytes)
		imgObj.WriteString("\nendstream")
		imgID := addObj(imgObj.Bytes())

		var cs bytes.Buffer
		cs.WriteString(fmt.Sprintf("q %.4f 0 0 %.4f %.4f %.4f cm /Im0 Do Q\n", bleedX1-bleedX0, bleedY1-bleedY0, bleedX0, bleedY0))

		if bleedMM > 0 && p.CropMarks {
			markLen := 5.0 * mmToPt
			offset := (bleedMM + 1.0) * mmToPt
			cs.WriteString("q 0.3 w 0 0 0 RG\n")
			cs.WriteString(fmt.Sprintf("%.4f %.4f m %.4f %.4f l S\n", trimX0-offset-markLen, trimY0, trimX0-offset, trimY0))
			cs.WriteString(fmt.Sprintf("%.4f %.4f m %.4f %.4f l S\n", trimX0, trimY0-offset-markLen, trimX0, trimY0-offset))
			cs.WriteString(fmt.Sprintf("%.4f %.4f m %.4f %.4f l S\n", trimX1+offset, trimY0, trimX1+offset+markLen, trimY0))
			cs.WriteString(fmt.Sprintf("%.4f %.4f m %.4f %.4f l S\n", trimX1, trimY0-offset-markLen, trimX1, trimY0-offset))
			cs.WriteString(fmt.Sprintf("%.4f %.4f m %.4f %.4f l S\n", trimX0-offset-markLen, trimY1, trimX0-offset, trimY1))
			cs.WriteString(fmt.Sprintf("%.4f %.4f m %.4f %.4f l S\n", trimX0, trimY1+offset, trimX0, trimY1+offset+markLen))
			cs.WriteString(fmt.Sprintf("%.4f %.4f m %.4f %.4f l S\n", trimX1+offset, trimY1, trimX1+offset+markLen, trimY1))
			cs.WriteString(fmt.Sprintf("%.4f %.4f m %.4f %.4f l S\n", trimX1, trimY1+offset, trimX1, trimY1+offset+markLen))
			cs.WriteString("Q\n")
		}

		if bleedMM > 0 && p.ColorBars {
			swW := 5.5 * mmToPt
			swH := 4.0 * mmToPt
			totalBarW := float64(len(colorSwatches)) * swW
			startX := (mediaW - totalBarW) / 2.0
			barY := bleedY1 + 2.5*mmToPt
			cs.WriteString("q 0.25 w 0.2 0.2 0.2 RG\n")
			for idx, rgb := range colorSwatches {
				sx := startX + float64(idx)*swW
				cs.WriteString(fmt.Sprintf("%.3f %.3f %.3f rg %.4f %.4f %.4f %.4f re B\n", rgb[0], rgb[1], rgb[2], sx, barY, swW, swH))
			}
			cs.WriteString("Q\n")
		}

		var contentObj bytes.Buffer
		contentObj.WriteString(fmt.Sprintf("<< /Length %d >>\nstream\n", cs.Len()))
		contentObj.Write(cs.Bytes())
		contentObj.WriteString("endstream")
		contentID := addObj(contentObj.Bytes())

		pageDict := fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.4f %.4f] /BleedBox [%.4f %.4f %.4f %.4f] /TrimBox [%.4f %.4f %.4f %.4f] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>",
			mediaW, mediaH, bleedX0, bleedY0, bleedX1, bleedY1, trimX0, trimY0, trimX1, trimY1, imgID, contentID,
		)
		addObj([]byte(pageDict))
	}

	xrefPos := buf.Len()
	buf.WriteString(fmt.Sprintf("xref\n0 %d\n", len(offsets)))
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i < len(offsets); i++ {
		buf.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[i]))
	}
	buf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R /Info 3 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xrefPos))
	return buf.Bytes(), nil
}

func pdfEscapeString(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "(", "\\(")
	s = strings.ReplaceAll(s, ")", "\\)")
	var out strings.Builder
	for _, r := range s {
		if r >= 32 && r <= 126 {
			out.WriteRune(r)
		} else {
			out.WriteByte(' ')
		}
	}
	return out.String()
}

// ---------------------------------------------------------------------------
// AI Background Generation (Google AI Studio + OpenAI)
// ---------------------------------------------------------------------------

func buildRefinedBackgroundPrompt(userPrompt, palette, style string) string {
	base := "Ultra-refined minimalist luxury certificate background in landscape orientation. " +
		"Generous clean uncluttered light center area for typography readability. " +
		"Subtle editorial framing, delicate fine geometric or organic architectural border accents near the outer edges, " +
		"high-end cotton paper or subtle matte texture, soft balanced lighting, print-ready full-bleed composition extending smoothly to all edges. " +
		"CRITICAL: strictly NO text, NO letters, NO words, NO numbers, NO watermarks, NO logos, NO signatures, NO badges."
	var parts []string
	parts = append(parts, base)
	if style != "" {
		parts = append(parts, "Visual style: "+style+".")
	}
	if palette != "" {
		parts = append(parts, "Color palette: "+palette+".")
	}
	if userPrompt != "" {
		parts = append(parts, "Custom direction: "+userPrompt+".")
	}
	return strings.Join(parts, " ")
}

func generateBackgroundGemini(cfg Config, fullPrompt string) ([]byte, string, error) {
	if cfg.GeminiAPIKey == "" {
		return nil, "", errors.New("GEMINI_API_KEY não configurada no .env")
	}
	client := &http.Client{Timeout: 90 * time.Second}
	model := cfg.GeminiImageModel
	if strings.HasPrefix(model, "imagen") {
		url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:predict?key=%s", model, cfg.GeminiAPIKey)
		reqBody := map[string]any{"instances": []map[string]string{{"prompt": fullPrompt}}, "parameters": map[string]any{"sampleCount": 1, "aspectRatio": "4:3"}}
		b, _ := json.Marshal(reqBody)
		resp, err := client.Post(url, "application/json", bytes.NewReader(b))
		if err == nil {
			defer resp.Body.Close()
			raw, _ := io.ReadAll(resp.Body)
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				var parsed struct {
					Predictions []struct {
						BytesBase64Encoded string `json:"bytesBase64Encoded"`
						MimeType           string `json:"mimeType"`
					} `json:"predictions"`
				}
				if json.Unmarshal(raw, &parsed) == nil && len(parsed.Predictions) > 0 && parsed.Predictions[0].BytesBase64Encoded != "" {
					if imgBytes, err := base64.StdEncoding.DecodeString(parsed.Predictions[0].BytesBase64Encoded); err == nil {
						return imgBytes, envOrValue(parsed.Predictions[0].MimeType, "image/png"), nil
					}
				}
			}
		}
	}
	fallbackModel := model
	if strings.HasPrefix(fallbackModel, "imagen") {
		fallbackModel = "gemini-2.0-flash-exp-image-generation"
	}
	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s", fallbackModel, cfg.GeminiAPIKey)
	reqBody := map[string]any{"contents": []map[string]any{{"parts": []map[string]string{{"text": fullPrompt}}}}, "generationConfig": map[string]any{"responseModalities": []string{"IMAGE", "TEXT"}}}
	b, _ := json.Marshal(reqBody)
	resp, err := client.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, "", fmt.Errorf("erro ao conectar no Google AI Studio: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("Google AI Studio retornou HTTP %d: %s", resp.StatusCode, truncateStr(string(raw), 240))
	}
	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					InlineData *struct {
						MimeType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, "", err
	}
	for _, c := range parsed.Candidates {
		for _, p := range c.Content.Parts {
			if p.InlineData != nil && p.InlineData.Data != "" {
				imgBytes, err := base64.StdEncoding.DecodeString(p.InlineData.Data)
				if err != nil {
					return nil, "", err
				}
				return imgBytes, envOrValue(p.InlineData.MimeType, "image/png"), nil
			}
		}
	}
	return nil, "", errors.New("o Google AI Studio não retornou imagem na resposta")
}

func generateBackgroundOpenAI(cfg Config, fullPrompt string) ([]byte, string, error) {
	if cfg.OpenAIAPIKey == "" {
		return nil, "", errors.New("OPENAI_API_KEY não configurada no .env")
	}
	client := &http.Client{Timeout: 90 * time.Second}
	model := cfg.OpenAIImageModel
	size := "1536x1024"
	if strings.Contains(model, "dall-e") {
		size = "1792x1024"
	}
	reqBody := map[string]any{"model": model, "prompt": fullPrompt, "size": size, "n": 1}
	if strings.Contains(model, "dall-e") {
		reqBody["response_format"] = "b64_json"
	}
	b, _ := json.Marshal(reqBody)
	req, _ := http.NewRequest(http.MethodPost, "https://api.openai.com/v1/images/generations", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.OpenAIAPIKey)
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("erro ao conectar na OpenAI: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("OpenAI retornou HTTP %d: %s", resp.StatusCode, truncateStr(string(raw), 240))
	}
	var parsed struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Data) == 0 {
		return nil, "", errors.New("resposta inválida da OpenAI")
	}
	if parsed.Data[0].B64JSON != "" {
		imgBytes, err := base64.StdEncoding.DecodeString(parsed.Data[0].B64JSON)
		return imgBytes, "image/png", err
	}
	if parsed.Data[0].URL != "" {
		r2, err := client.Get(parsed.Data[0].URL)
		if err != nil {
			return nil, "", err
		}
		defer r2.Body.Close()
		imgBytes, err := io.ReadAll(r2.Body)
		return imgBytes, "image/png", err
	}
	return nil, "", errors.New("OpenAI não retornou imagem")
}

// ---------------------------------------------------------------------------
// Evolution API (Optional WhatsApp Document Sending)
// ---------------------------------------------------------------------------

func sendEvolutionDocument(cfg Config, phone, caption, filename, mimeType string, fileBytes []byte) error {
	if cfg.WhatsAppAPIURL == "" || cfg.WhatsAppAPIKey == "" || cfg.WhatsAppInstance == "" {
		return errors.New("Evolution API não configurada no .env")
	}
	digits := digitsOnly(phone)
	if len(digits) < 10 {
		return errors.New("número de WhatsApp inválido")
	}
	if len(digits) <= 11 {
		digits = "55" + digits
	}
	url := fmt.Sprintf("%s/message/sendMedia/%s", cfg.WhatsAppAPIURL, cfg.WhatsAppInstance)
	payload := map[string]any{
		"number": digits, "mediatype": "document", "mimetype": mimeType,
		"caption": caption, "media": base64.StdEncoding.EncodeToString(fileBytes), "fileName": filename,
	}
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", cfg.WhatsAppAPIKey)
	client := &http.Client{Timeout: 45 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("erro ao conectar na Evolution API: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Evolution API retornou HTTP %d: %s", resp.StatusCode, truncateStr(string(raw), 240))
	}
	return nil
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func envOrValue(v, fallback string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return fallback
	}
	return v
}

// ---------------------------------------------------------------------------
// HTTP Server & Handlers
// ---------------------------------------------------------------------------

type App struct {
	cfg   Config
	store *Store
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (a *App) currentUser(r *http.Request) (string, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		return "", false
	}
	return verifySession(c.Value, a.cfg.SessionSecret)
}

func (a *App) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.currentUser(r); !ok {
			writeErr(w, http.StatusUnauthorized, "sessão expirada ou não autenticado")
			return
		}
		next(w, r)
	}
}


func (a *App) serveStaticPWA(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := webFS.ReadFile("web/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(data)
	}
}

func (a *App) serveIndex(w http.ResponseWriter, r *http.Request) {
	data, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "interface não encontrada", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	_, _ = w.Write(data)
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "studio-cert", "time": time.Now().Format(time.RFC3339)})
}

func (a *App) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	user, auth := a.currentUser(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":      auth,
		"username":           user,
		"app_url":            a.cfg.AppURL,
		"default_issuer":     a.cfg.DefaultIssuerName,
		"ai_gemini_enabled":  a.cfg.GeminiAPIKey != "",
		"ai_openai_enabled":  a.cfg.OpenAIAPIKey != "",
		"whatsapp_api_ready": a.cfg.WhatsAppAPIURL != "" && a.cfg.WhatsAppAPIKey != "" && a.cfg.WhatsAppInstance != "",
	})
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	h := hashPassword(req.Password, a.cfg.SessionSecret)
	a.store.mu.RLock()
	var found *User
	for i := range a.store.data.Users {
		u := &a.store.data.Users[i]
		if strings.EqualFold(u.Username, req.Username) && hmac.Equal([]byte(u.PasswordHash), []byte(h)) {
			found = u
			break
		}
	}
	a.store.mu.RUnlock()
	if found == nil {
		writeErr(w, http.StatusUnauthorized, "usuário ou senha inválidos")
		return
	}
	token := signSession(found.Username, a.cfg.SessionSecret)
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "username": found.Username, "display_name": found.DisplayName})
}

func (a *App) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
		return
	}
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	if len(req.Username) < 3 || len(req.Password) < 4 {
		writeErr(w, http.StatusBadRequest, "informe usuário (mín. 3) e senha (mín. 4 caracteres)")
		return
	}
	if req.DisplayName == "" {
		req.DisplayName = req.Username
	}
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	for _, u := range a.store.data.Users {
		if strings.EqualFold(u.Username, req.Username) {
			writeErr(w, http.StatusConflict, "usuário já existe")
			return
		}
	}
	user := User{ID: newID("usr"), Username: req.Username, DisplayName: req.DisplayName, PasswordHash: hashPassword(req.Password, a.cfg.SessionSecret), Role: "editor", CreatedAt: time.Now()}
	a.store.data.Users = append(a.store.data.Users, user)
	if err := a.store.saveLocked(); err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao salvar usuário")
		return
	}
	token := signSession(user.Username, a.cfg.SessionSecret)
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600})
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "username": user.Username, "display_name": user.DisplayName})
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) handleAssets(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		kind := r.URL.Query().Get("kind")
		a.store.mu.RLock()
		var out []Asset
		for _, item := range a.store.data.Assets {
			if kind == "" || item.Kind == kind {
				out = append(out, item)
			}
		}
		a.store.mu.RUnlock()
		sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		if err := r.ParseMultipartForm(20 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "erro ao ler upload (máx. 20MB)")
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "arquivo não enviado")
			return
		}
		defer file.Close()
		raw, err := io.ReadAll(io.LimitReader(file, 20<<20))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "erro ao ler arquivo")
			return
		}
		mime := http.DetectContentType(raw)
		if mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" {
			writeErr(w, http.StatusBadRequest, "formato não suportado: envie JPEG ou PNG")
			return
		}
		kind := envOrValue(r.FormValue("kind"), "background")
		name := envOrValue(r.FormValue("name"), strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename)))
		ext := ".png"
		if mime == "image/jpeg" {
			ext = ".jpg"
		} else if mime == "image/webp" {
			ext = ".webp"
		}
		id := newID("ast")
		filename := id + ext
		if err := os.WriteFile(filepath.Join(a.store.assetDir, filename), raw, 0o644); err != nil {
			writeErr(w, http.StatusInternalServerError, "erro ao gravar imagem")
			return
		}
		asset := Asset{ID: id, Name: name, Kind: kind, Source: "upload", MimeType: mime, Filename: filename, CreatedAt: time.Now()}
		a.store.mu.Lock()
		a.store.data.Assets = append(a.store.data.Assets, asset)
		err = a.store.saveLocked()
		a.store.mu.Unlock()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "erro ao salvar registro")
			return
		}
		writeJSON(w, http.StatusCreated, asset)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
	}
}

func (a *App) handleAssetDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/assets/")
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	for i, item := range a.store.data.Assets {
		if item.ID == id {
			a.store.data.Assets = append(a.store.data.Assets[:i], a.store.data.Assets[i+1:]...)
			_ = os.Remove(filepath.Join(a.store.assetDir, item.Filename))
			_ = a.store.saveLocked()
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
	}
	writeErr(w, http.StatusNotFound, "asset não encontrado")
}

func (a *App) handleServeAssetFile(w http.ResponseWriter, r *http.Request) {
	filename := filepath.Base(strings.TrimPrefix(r.URL.Path, "/assets/"))
	fullPath := filepath.Join(a.store.assetDir, filename)
	if _, err := os.Stat(fullPath); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, fullPath)
}

func (a *App) handleGenerateBackgroundAI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
		return
	}
	var req struct {
		Provider string `json:"provider"`
		Prompt   string `json:"prompt"`
		Style    string `json:"style"`
		Palette  string `json:"palette"`
		Name     string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	fullPrompt := buildRefinedBackgroundPrompt(req.Prompt, req.Palette, req.Style)
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		if a.cfg.GeminiAPIKey != "" {
			provider = "gemini"
		} else if a.cfg.OpenAIAPIKey != "" {
			provider = "openai"
		}
	}
	var imgBytes []byte
	var mime string
	var err error
	source := "ai_gemini"
	switch provider {
	case "gemini":
		imgBytes, mime, err = generateBackgroundGemini(a.cfg, fullPrompt)
		source = "ai_gemini"
	case "openai":
		imgBytes, mime, err = generateBackgroundOpenAI(a.cfg, fullPrompt)
		source = "ai_openai"
	default:
		writeErr(w, http.StatusBadRequest, "configure GEMINI_API_KEY ou OPENAI_API_KEY no .env para gerar backgrounds com IA")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	ext := ".png"
	if mime == "image/jpeg" {
		ext = ".jpg"
	}
	id := newID("bgai")
	filename := id + ext
	if err := os.WriteFile(filepath.Join(a.store.assetDir, filename), imgBytes, 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao gravar background gerado")
		return
	}
	name := envOrValue(req.Name, "IA "+time.Now().Format("02/01 15:04"))
	asset := Asset{ID: id, Name: name, Kind: "background", Source: source, MimeType: mime, Filename: filename, Prompt: req.Prompt, CreatedAt: time.Now()}
	a.store.mu.Lock()
	a.store.data.Assets = append(a.store.data.Assets, asset)
	err = a.store.saveLocked()
	a.store.mu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "erro ao salvar asset")
		return
	}
	writeJSON(w, http.StatusCreated, asset)
}

func (a *App) handleImportParse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
		return
	}
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(15 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "erro ao ler arquivo")
			return
		}
		normalize := r.FormValue("normalize_case") != "false"
		file, header, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "arquivo não enviado")
			return
		}
		defer file.Close()
		raw, err := io.ReadAll(io.LimitReader(file, 15<<20))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "erro ao ler arquivo")
			return
		}
		ext := strings.ToLower(filepath.Ext(header.Filename))
		var rows []ParsedRow
		if ext == ".xlsx" {
			rows, err = parseXLSXBytes(raw, normalize)
		} else if ext == ".csv" {
			rows, err = parseCSVBytes(raw, normalize)
		} else {
			rows = parsePlainTextList(string(raw), normalize)
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "count": len(rows)})
		return
	}
	var req struct {
		Text          string `json:"text"`
		NormalizeCase bool   `json:"normalize_case"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	rows := parsePlainTextList(req.Text, req.NormalizeCase)
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "count": len(rows)})
}

func (a *App) handleTemplates(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		a.store.mu.RLock()
		out := make([]Template, len(a.store.data.Templates))
		copy(out, a.store.data.Templates)
		a.store.mu.RUnlock()
		sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		var req struct {
			Name   string     `json:"name"`
			Design CertDesign `json:"design"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "JSON inválido")
			return
		}
		if strings.TrimSpace(req.Name) == "" {
			writeErr(w, http.StatusBadRequest, "informe um nome para o modelo")
			return
		}
		tpl := Template{ID: newID("tpl"), Name: strings.TrimSpace(req.Name), Design: req.Design, CreatedAt: time.Now()}
		a.store.mu.Lock()
		a.store.data.Templates = append(a.store.data.Templates, tpl)
		err := a.store.saveLocked()
		a.store.mu.Unlock()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "erro ao salvar modelo")
			return
		}
		writeJSON(w, http.StatusCreated, tpl)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
	}
}

func (a *App) handleTemplateDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/templates/")
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	for i, t := range a.store.data.Templates {
		if t.ID == id {
			a.store.data.Templates = append(a.store.data.Templates[:i], a.store.data.Templates[i+1:]...)
			_ = a.store.saveLocked()
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
	}
	writeErr(w, http.StatusNotFound, "modelo não encontrado")
}

type BatchSummary struct {
	Batch
	CertCount        int `json:"cert_count"`
	ValidCount       int `json:"valid_count"`
	TotalViews       int `json:"total_views"`
	TotalDownloads   int `json:"total_downloads"`
	TotalValidations int `json:"total_validations"`
}

func (a *App) handleBatches(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		a.store.mu.RLock()
		stats := map[string]*BatchSummary{}
		for _, b := range a.store.data.Batches {
			cp := b
			stats[b.ID] = &BatchSummary{Batch: cp}
		}
		for _, c := range a.store.data.Certificates {
			if st, ok := stats[c.BatchID]; ok {
				st.CertCount++
				if c.Status == "valid" {
					st.ValidCount++
				}
				st.TotalViews += c.Views
				st.TotalDownloads += c.Downloads
				st.TotalValidations += c.Validations
			}
		}
		a.store.mu.RUnlock()
		out := make([]BatchSummary, 0, len(stats))
		for _, st := range stats {
			out = append(out, *st)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		user, _ := a.currentUser(r)
		var req struct {
			Name             string      `json:"name"`
			ReferenceDateISO string      `json:"reference_date_iso"`
			AllowPublicPDF   bool        `json:"allow_public_pdf"`
			Design           CertDesign  `json:"design"`
			Recipients       []ParsedRow `json:"recipients"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "JSON inválido")
			return
		}
		if len(req.Recipients) == 0 {
			writeErr(w, http.StatusBadRequest, "adicione ao menos 1 participante para emitir")
			return
		}
		now := time.Now()
		name := envOrValue(req.Name, envOrValue(req.Design.CourseTitle, "Turma "+now.Format("02/01/2006")))
		refDate := strings.TrimSpace(req.ReferenceDateISO)
		if len(refDate) != 10 {
			refDate = now.Format("2006-01-02")
		}
		instructor := ""
		if len(req.Design.Signers) > 0 {
			s0 := req.Design.Signers[0]
			instructor = strings.TrimSpace(s0.Name)
			if s0.Credentials != "" {
				instructor += " (" + strings.TrimSpace(s0.Credentials) + ")"
			}
		}
		issuer := envOrValue(req.Design.IssuerName, a.cfg.DefaultIssuerName)
		req.Design.IssuerName = issuer
		if req.Design.PaperWidthMM <= 0 {
			req.Design.PaperWidthMM = 297
		}
		if req.Design.PaperHeightMM <= 0 {
			req.Design.PaperHeightMM = 210
		}
		if req.Design.PrintDPI <= 0 {
			req.Design.PrintDPI = 300
		}
		batch := Batch{
			ID:               newID("turma"),
			ShareToken:       newLongToken("t"),
			Name:             name,
			ReferenceDateISO: refDate,
			IssuerName:       issuer,
			CourseTitle:      req.Design.CourseTitle,
			CourseModality:   req.Design.CourseModality,
			Workload:         req.Design.Workload,
			CourseDates:      req.Design.CourseDates,
			InstructorName:   instructor,
			Design:           req.Design,
			AllowPublicPDF:   req.AllowPublicPDF,
			CreatedAt:        now,
			CreatedBy:        user,
		}
		var createdCerts []Certificate
		year := now.Year()
		if y, err := strconv.Atoi(refDate[:4]); err == nil && y >= 2000 {
			year = y
		}
		for _, rec := range req.Recipients {
			rName := strings.TrimSpace(rec.Name)
			if rName == "" {
				continue
			}
			wl := envOrValue(rec.Workload, batch.Workload)
			cert := Certificate{
				ID:             newID("cert"),
				BatchID:        batch.ID,
				Code:           generateCertCode("CI", year),
				RecipientName:  rName,
				RecipientDoc:   strings.TrimSpace(rec.Doc),
				RecipientPhone: strings.TrimSpace(rec.Phone),
				Workload:       wl,
				Notes:          strings.TrimSpace(rec.Notes),
				Status:         "valid",
				IssuedAt:       now,
			}
			cert.SHA256 = computeCertHash(batch, cert)
			createdCerts = append(createdCerts, cert)
		}
		a.store.mu.Lock()
		a.store.data.Batches = append(a.store.data.Batches, batch)
		a.store.data.Certificates = append(a.store.data.Certificates, createdCerts...)
		err := a.store.saveLocked()
		a.store.mu.Unlock()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "erro ao gravar turma")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"batch": batch, "certificates": createdCerts})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
	}
}

func (a *App) handleBatchDetail(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/batches/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, http.StatusBadRequest, "ID da turma inválido")
		return
	}
	batchID := parts[0]
	if len(parts) == 2 && parts[1] == "export-zip" && r.Method == http.MethodPost {
		a.handleBatchExportZip(w, r, batchID)
		return
	}
	if len(parts) == 2 && parts[1] == "export-multipage" && r.Method == http.MethodPost {
		a.handleBatchExportMultipage(w, r, batchID)
		return
	}
	if len(parts) == 2 && parts[1] == "whatsapp-zip" && r.Method == http.MethodPost {
		a.handleBatchWhatsAppZip(w, r, batchID)
		return
	}
	switch r.Method {
	case http.MethodGet:
		a.store.mu.RLock()
		var batch *Batch
		for i := range a.store.data.Batches {
			if a.store.data.Batches[i].ID == batchID {
				cp := a.store.data.Batches[i]
				batch = &cp
				break
			}
		}
		if batch == nil {
			a.store.mu.RUnlock()
			writeErr(w, http.StatusNotFound, "turma não encontrada")
			return
		}
		var certs []Certificate
		for _, c := range a.store.data.Certificates {
			if c.BatchID == batchID {
				certs = append(certs, c)
			}
		}
		a.store.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"batch": batch, "certificates": certs})
	case http.MethodDelete:
		a.store.mu.Lock()
		defer a.store.mu.Unlock()
		found := false
		var newBatches []Batch
		for _, b := range a.store.data.Batches {
			if b.ID == batchID {
				found = true
				continue
			}
			newBatches = append(newBatches, b)
		}
		if !found {
			writeErr(w, http.StatusNotFound, "turma não encontrada")
			return
		}
		var newCerts []Certificate
		for _, c := range a.store.data.Certificates {
			if c.BatchID != batchID {
				newCerts = append(newCerts, c)
			}
		}
		a.store.data.Batches = newBatches
		a.store.data.Certificates = newCerts
		_ = a.store.saveLocked()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
	}
}

// Public read-only Client Kit route for a shared batch (/api/public/batch/{shareToken}...)
func (a *App) handlePublicBatch(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/public/batch/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, http.StatusBadRequest, "token da turma inválido")
		return
	}
	shareToken := parts[0]

	a.store.mu.RLock()
	var batch *Batch
	for i := range a.store.data.Batches {
		if a.store.data.Batches[i].ShareToken == shareToken {
			cp := a.store.data.Batches[i]
			batch = &cp
			break
		}
	}
	if batch == nil {
		a.store.mu.RUnlock()
		writeErr(w, http.StatusNotFound, "turma compartilhada não encontrada")
		return
	}
	var certs []Certificate
	for _, c := range a.store.data.Certificates {
		if c.BatchID == batch.ID {
			certs = append(certs, c)
		}
	}
	a.store.mu.RUnlock()

	if len(parts) == 2 && parts[1] == "export-zip" && r.Method == http.MethodPost {
		a.handleBatchExportZip(w, r, batch.ID)
		return
	}
	if len(parts) == 2 && parts[1] == "export-multipage" && r.Method == http.MethodPost {
		a.handleBatchExportMultipage(w, r, batch.ID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batch": batch, "certificates": certs, "app_url": a.cfg.AppURL})
}

func (a *App) handleCertificateActions(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/certificates/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 2 {
		writeErr(w, http.StatusBadRequest, "rota inválida")
		return
	}
	certID, action := parts[0], parts[1]
	switch action {
	case "status":
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
			return
		}
		var req struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "JSON inválido")
			return
		}
		a.store.mu.Lock()
		defer a.store.mu.Unlock()
		for i := range a.store.data.Certificates {
			if a.store.data.Certificates[i].ID == certID {
				if req.Status == "revoked" {
					now := time.Now()
					a.store.data.Certificates[i].Status = "revoked"
					a.store.data.Certificates[i].RevokedReason = strings.TrimSpace(req.Reason)
					a.store.data.Certificates[i].RevokedAt = &now
				} else {
					a.store.data.Certificates[i].Status = "valid"
					a.store.data.Certificates[i].RevokedReason = ""
					a.store.data.Certificates[i].RevokedAt = nil
				}
				_ = a.store.saveLocked()
				writeJSON(w, http.StatusOK, a.store.data.Certificates[i])
				return
			}
		}
		writeErr(w, http.StatusNotFound, "certificado não encontrado")
	case "whatsapp":
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
			return
		}
		var req struct {
			RecipientName string  `json:"recipient_name"`
			Phone         string  `json:"phone"`
			Message       string  `json:"message"`
			SendViaAPI    bool    `json:"send_via_api"`
			JPEGDataURL   string  `json:"jpeg_data_url"`
			PaperWidthMM  float64 `json:"paper_width_mm"`
			PaperHeightMM float64 `json:"paper_height_mm"`
			BleedMM       float64 `json:"bleed_mm"`
			CropMarks     bool    `json:"crop_marks"`
			ColorBars     bool    `json:"color_bars"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "JSON inválido")
			return
		}
		a.store.mu.Lock()
		var certPtr *Certificate
		var batch Batch
		for i := range a.store.data.Certificates {
			if a.store.data.Certificates[i].ID == certID {
				certPtr = &a.store.data.Certificates[i]
				break
			}
		}
		if certPtr == nil {
			a.store.mu.Unlock()
			writeErr(w, http.StatusNotFound, "certificado não encontrado")
			return
		}
		for _, b := range a.store.data.Batches {
			if b.ID == certPtr.BatchID {
				batch = b
				break
			}
		}
		now := time.Now()
		certPtr.WhatsAppSentAt = &now
		certPtr.WhatsAppPhone = strings.TrimSpace(req.Phone)
		certCopy := *certPtr
		_ = a.store.saveLocked()
		a.store.mu.Unlock()
		if req.SendViaAPI {
			jpg, err := decodeDataURL(req.JPEGDataURL)
			if err != nil {
				writeErr(w, http.StatusBadRequest, "imagem do certificado inválida")
				return
			}
			pdfBytes, err := buildProfessionalPDF([]PDFPageInput{{JPEGBytes: jpg, PaperWidthMM: req.PaperWidthMM, PaperHeightMM: req.PaperHeightMM, BleedMM: req.BleedMM, CropMarks: req.CropMarks, ColorBars: req.ColorBars}}, batch.CourseTitle, batch.IssuerName)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			fname := sanitizeFilename(certCopy.RecipientName) + ".pdf"
			if err := sendEvolutionDocument(a.cfg, req.Phone, req.Message, fname, "application/pdf", pdfBytes); err != nil {
				writeErr(w, http.StatusBadGateway, err.Error())
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "certificate": certCopy})
	default:
		writeErr(w, http.StatusNotFound, "ação não encontrada")
	}
}

func decodeDataURL(dataURL string) ([]byte, error) {
	if idx := strings.Index(dataURL, ","); idx >= 0 {
		dataURL = dataURL[idx+1:]
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(dataURL))
}

func (a *App) handleBuildSinglePDF(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
		return
	}
	var req struct {
		JPEGDataURL   string  `json:"jpeg_data_url"`
		PaperWidthMM  float64 `json:"paper_width_mm"`
		PaperHeightMM float64 `json:"paper_height_mm"`
		BleedMM       float64 `json:"bleed_mm"`
		CropMarks     bool    `json:"crop_marks"`
		ColorBars     bool    `json:"color_bars"`
		Filename      string  `json:"filename"`
		Title         string  `json:"title"`
		Issuer        string  `json:"issuer"`
		PublicCode    string  `json:"public_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	jpg, err := decodeDataURL(req.JPEGDataURL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "JPEG inválido")
		return
	}
	pdfBytes, err := buildProfessionalPDF([]PDFPageInput{{JPEGBytes: jpg, PaperWidthMM: req.PaperWidthMM, PaperHeightMM: req.PaperHeightMM, BleedMM: req.BleedMM, CropMarks: req.CropMarks, ColorBars: req.ColorBars}}, envOrValue(req.Title, "Certificado"), envOrValue(req.Issuer, a.cfg.DefaultIssuerName))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.PublicCode != "" {
		a.incrementCertMetric(req.PublicCode, "download")
	}
	fname := sanitizeFilename(envOrValue(req.Filename, "Certificado")) + ".pdf"
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fname))
	_, _ = w.Write(pdfBytes)
}

type BatchFrameItem struct {
	CertID        string `json:"cert_id"`
	RecipientName string `json:"recipient_name"`
	Code          string `json:"code"`
	JPEGDataURL   string `json:"jpeg_data_url"`
}

func (a *App) handleBatchExportZip(w http.ResponseWriter, r *http.Request, batchID string) {
	var req struct {
		Kind          string           `json:"kind"`
		PaperWidthMM  float64          `json:"paper_width_mm"`
		PaperHeightMM float64          `json:"paper_height_mm"`
		BleedMM       float64          `json:"bleed_mm"`
		CropMarks     bool             `json:"crop_marks"`
		ColorBars     bool             `json:"color_bars"`
		Items         []BatchFrameItem `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if len(req.Items) == 0 {
		writeErr(w, http.StatusBadRequest, "nenhum certificado enviado")
		return
	}
	a.store.mu.RLock()
	var batch *Batch
	for i := range a.store.data.Batches {
		if a.store.data.Batches[i].ID == batchID {
			cp := a.store.data.Batches[i]
			batch = &cp
			break
		}
	}
	a.store.mu.RUnlock()
	if batch == nil {
		writeErr(w, http.StatusNotFound, "turma não encontrada")
		return
	}
	pw, ph := req.PaperWidthMM, req.PaperHeightMM
	if pw <= 0 {
		pw = batch.Design.PaperWidthMM
	}
	if ph <= 0 {
		ph = batch.Design.PaperHeightMM
	}
	kind := "normal"
	bleed, crops, bars := 0.0, false, false
	if req.Kind == "print" {
		kind = "print"
		bleed = req.BleedMM
		if bleed <= 0 {
			bleed = 3
		}
		crops = req.CropMarks
		bars = req.ColorBars
	}
	zipName := buildBatchZipName(*batch, kind)
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	usedNames := map[string]int{}
	for idx, item := range req.Items {
		jpg, err := decodeDataURL(item.JPEGDataURL)
		if err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("erro no item %d: %v", idx+1, err))
			return
		}
		pdfBytes, err := buildProfessionalPDF([]PDFPageInput{{JPEGBytes: jpg, PaperWidthMM: pw, PaperHeightMM: ph, BleedMM: bleed, CropMarks: crops, ColorBars: bars}}, batch.CourseTitle, batch.IssuerName)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		base := sanitizeFilename(item.RecipientName)
		usedNames[base]++
		suffix := ""
		if usedNames[base] > 1 {
			suffix = fmt.Sprintf("_%d", usedNames[base])
		}
		fw, err := zw.Create(fmt.Sprintf("%02d_%s%s.pdf", idx+1, base, suffix))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, _ = fw.Write(pdfBytes)
	}
	if err := zw.Close(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	token := newID("zip")
	diskPath := filepath.Join(a.store.expDir, token+".zip")
	if err := os.WriteFile(diskPath, zipBuf.Bytes(), 0o644); err == nil {
		a.store.mu.Lock()
		a.store.data.Exports = append(a.store.data.Exports, ExportLink{Token: token, BatchID: batchID, Kind: kind, Filename: zipName, FilePath: diskPath, CreatedAt: time.Now()})
		for i := range a.store.data.Batches {
			if a.store.data.Batches[i].ID == batchID {
				if kind == "print" {
					a.store.data.Batches[i].PrintZipToken = token
					a.store.data.Batches[i].PrintZipName = zipName
				} else {
					a.store.data.Batches[i].NormalZipToken = token
					a.store.data.Batches[i].NormalZipName = zipName
				}
				break
			}
		}
		_ = a.store.saveLocked()
		a.store.mu.Unlock()
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", zipName))
	w.Header().Set("X-Export-Token", token)
	_, _ = w.Write(zipBuf.Bytes())
}

func (a *App) handleBatchExportMultipage(w http.ResponseWriter, r *http.Request, batchID string) {
	var req struct {
		Kind          string           `json:"kind"`
		PaperWidthMM  float64          `json:"paper_width_mm"`
		PaperHeightMM float64          `json:"paper_height_mm"`
		BleedMM       float64          `json:"bleed_mm"`
		CropMarks     bool             `json:"crop_marks"`
		ColorBars     bool             `json:"color_bars"`
		Items         []BatchFrameItem `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	a.store.mu.RLock()
	var batch *Batch
	for i := range a.store.data.Batches {
		if a.store.data.Batches[i].ID == batchID {
			cp := a.store.data.Batches[i]
			batch = &cp
			break
		}
	}
	a.store.mu.RUnlock()
	if batch == nil {
		writeErr(w, http.StatusNotFound, "turma não encontrada")
		return
	}
	pw, ph := req.PaperWidthMM, req.PaperHeightMM
	if pw <= 0 {
		pw = batch.Design.PaperWidthMM
	}
	if ph <= 0 {
		ph = batch.Design.PaperHeightMM
	}
	bleed, crops, bars, suffix := 0.0, false, false, "Normal_Multipagina"
	if req.Kind == "print" {
		bleed = req.BleedMM
		if bleed <= 0 {
			bleed = 3
		}
		crops = req.CropMarks
		bars = req.ColorBars
		suffix = "Impressao_Multipagina"
	}
	var pages []PDFPageInput
	for _, item := range req.Items {
		jpg, err := decodeDataURL(item.JPEGDataURL)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "imagem inválida")
			return
		}
		pages = append(pages, PDFPageInput{JPEGBytes: jpg, PaperWidthMM: pw, PaperHeightMM: ph, BleedMM: bleed, CropMarks: crops, ColorBars: bars})
	}
	pdfBytes, err := buildProfessionalPDF(pages, batch.CourseTitle, batch.IssuerName)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	dateISO := batch.ReferenceDateISO
	if len(dateISO) != 10 {
		dateISO = batch.CreatedAt.Format("2006-01-02")
	}
	fname := fmt.Sprintf("%s_%s_%s.pdf", dateISO, sanitizeFilename(batch.Name), suffix)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fname))
	_, _ = w.Write(pdfBytes)
}

func (a *App) handleBatchWhatsAppZip(w http.ResponseWriter, r *http.Request, batchID string) {
	var req struct {
		Token   string `json:"token"`
		Phone   string `json:"phone"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	a.store.mu.RLock()
	var exp *ExportLink
	for i := range a.store.data.Exports {
		if a.store.data.Exports[i].Token == req.Token && a.store.data.Exports[i].BatchID == batchID {
			cp := a.store.data.Exports[i]
			exp = &cp
			break
		}
	}
	a.store.mu.RUnlock()
	if exp == nil {
		writeErr(w, http.StatusNotFound, "pacote ZIP não encontrado — gere o pacote primeiro")
		return
	}
	raw, err := os.ReadFile(exp.FilePath)
	if err != nil {
		writeErr(w, http.StatusNotFound, "arquivo ZIP não encontrado no disco")
		return
	}
	if err := sendEvolutionDocument(a.cfg, req.Phone, req.Message, exp.Filename, "application/zip", raw); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) handlePublicDownloadExport(w http.ResponseWriter, r *http.Request) {
	token := strings.Trim(strings.TrimPrefix(r.URL.Path, "/d/"), "/")
	a.store.mu.RLock()
	var exp *ExportLink
	for i := range a.store.data.Exports {
		if a.store.data.Exports[i].Token == token {
			cp := a.store.data.Exports[i]
			exp = &cp
			break
		}
	}
	a.store.mu.RUnlock()
	if exp == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", exp.Filename))
	http.ServeFile(w, r, exp.FilePath)
}

func (a *App) incrementCertMetric(code, kind string) {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	now := time.Now()
	for i := range a.store.data.Certificates {
		if strings.EqualFold(a.store.data.Certificates[i].Code, code) {
			switch kind {
			case "view":
				a.store.data.Certificates[i].Views++
			case "download":
				a.store.data.Certificates[i].Downloads++
			case "validate":
				a.store.data.Certificates[i].Validations++
			}
			a.store.data.Certificates[i].LastAccessAt = &now
			_ = a.store.saveLocked()
			return
		}
	}
}

func (a *App) handlePublicCertificateLookup(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/public/cert/"))
	mode := r.URL.Query().Get("mode")
	if query == "" {
		writeErr(w, http.StatusBadRequest, "código não informado")
		return
	}
	a.store.mu.Lock()
	var cert *Certificate
	var batch *Batch
	now := time.Now()
	for i := range a.store.data.Certificates {
		c := &a.store.data.Certificates[i]
		if strings.EqualFold(c.Code, query) || strings.EqualFold(c.SHA256, query) {
			if mode == "validate" {
				c.Validations++
				c.LastAccessAt = &now
			} else if mode == "view" {
				c.Views++
				c.LastAccessAt = &now
			}
			cp := *c
			cert = &cp
			_ = a.store.saveLocked()
			break
		}
	}
	if cert != nil {
		for i := range a.store.data.Batches {
			if a.store.data.Batches[i].ID == cert.BatchID {
				cp := a.store.data.Batches[i]
				batch = &cp
				break
			}
		}
	}
	a.store.mu.Unlock()
	if cert == nil || batch == nil {
		writeErr(w, http.StatusNotFound, "certificado não encontrado na base oficial")
		return
	}
	expectedHash := computeCertHash(*batch, *cert)
	writeJSON(w, http.StatusOK, map[string]any{"certificate": cert, "batch": batch, "hash_verified": expectedHash == cert.SHA256, "app_url": a.cfg.AppURL})
}


// ---------------------------------------------------------------------------
// Proofing & Approval Workflow (/api/proofs & Public /api/public/proof/{token})
// ---------------------------------------------------------------------------

func (a *App) handleProofs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		a.store.mu.RLock()
		out := make([]Proof, len(a.store.data.Proofs))
		copy(out, a.store.data.Proofs)
		a.store.mu.RUnlock()
		sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
		writeJSON(w, http.StatusOK, out)

	case http.MethodPost:
		user, _ := a.currentUser(r)
		var req struct {
			BatchName        string        `json:"batch_name"`
			ReferenceDateISO string        `json:"reference_date_iso"`
			AllowPublicPDF   bool          `json:"allow_public_pdf"`
			ApproverNameHint string        `json:"approver_name_hint"`
			ApproverPhone    string        `json:"approver_phone"`
			Design           CertDesign    `json:"design"`
			Recipients       []ParsedRow   `json:"recipients"`
			Options          []ProofOption `json:"options"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "JSON inválido")
			return
		}
		if len(req.Options) < 2 || len(req.Options) > 7 {
			writeErr(w, http.StatusBadRequest, "selecione entre 2 e 7 modelos para enviar para aprovação")
			return
		}
		for i := range req.Options {
			if req.Options[i].ID == "" {
				req.Options[i].ID = fmt.Sprintf("opt_%d", i+1)
			}
		}
		now := time.Now()
		refDate := strings.TrimSpace(req.ReferenceDateISO)
		if len(refDate) != 10 {
			refDate = now.Format("2006-01-02")
		}
		if req.Design.PaperWidthMM <= 0 {
			req.Design.PaperWidthMM = 297
		}
		if req.Design.PaperHeightMM <= 0 {
			req.Design.PaperHeightMM = 210
		}
		if req.Design.PrintDPI <= 0 {
			req.Design.PrintDPI = 300
		}
		p := Proof{
			ID:               newID("prf"),
			Token:            newLongToken("p"),
			BatchName:        envOrValue(req.BatchName, envOrValue(req.Design.CourseTitle, "Prova "+now.Format("02/01/2006"))),
			ReferenceDateISO: refDate,
			AllowPublicPDF:   req.AllowPublicPDF,
			ApproverNameHint: strings.TrimSpace(req.ApproverNameHint),
			ApproverPhone:    strings.TrimSpace(req.ApproverPhone),
			Design:           req.Design,
			Recipients:       req.Recipients,
			Options:          req.Options,
			Status:           "pending",
			CreatedAt:        now,
			CreatedBy:        user,
		}
		a.store.mu.Lock()
		a.store.data.Proofs = append(a.store.data.Proofs, p)
		err := a.store.saveLocked()
		a.store.mu.Unlock()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "erro ao salvar prova")
			return
		}
		writeJSON(w, http.StatusCreated, p)

	default:
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
	}
}

func (a *App) handleProofDetail(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/proofs/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, http.StatusBadRequest, "ID inválido")
		return
	}
	id := parts[0]

	if len(parts) == 2 && parts[1] == "produce" && r.Method == http.MethodPost {
		user, _ := a.currentUser(r)
		a.store.mu.Lock()
		var prf *Proof
		for i := range a.store.data.Proofs {
			if a.store.data.Proofs[i].ID == id {
				prf = &a.store.data.Proofs[i]
				break
			}
		}
		if prf == nil {
			a.store.mu.Unlock()
			writeErr(w, http.StatusNotFound, "prova não encontrada")
			return
		}
		if (prf.Status != "approved" && prf.Status != "sent_to_production") || prf.ApprovedOptionID == "" {
			a.store.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "esta prova ainda não possui um modelo aprovado")
			return
		}
		var chosen *ProofOption
		for i := range prf.Options {
			if prf.Options[i].ID == prf.ApprovedOptionID {
				chosen = &prf.Options[i]
				break
			}
		}
		if chosen == nil {
			a.store.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "modelo aprovado não encontrado")
			return
		}

		design := prf.Design
		design.BackgroundID = chosen.BackgroundID
		design.BackgroundURL = chosen.BackgroundURL
		now := time.Now()
		instructor := ""
		if len(design.Signers) > 0 {
			instructor = strings.TrimSpace(design.Signers[0].Name)
			if design.Signers[0].Credentials != "" {
				instructor += " (" + strings.TrimSpace(design.Signers[0].Credentials) + ")"
			}
		}
		issuer := envOrValue(design.IssuerName, a.cfg.DefaultIssuerName)
		design.IssuerName = issuer
		batch := Batch{
			ID:               newID("turma"),
			ShareToken:       newLongToken("t"),
			Name:             prf.BatchName,
			ReferenceDateISO: prf.ReferenceDateISO,
			IssuerName:       issuer,
			CourseTitle:      design.CourseTitle,
			CourseModality:   design.CourseModality,
			Workload:         design.Workload,
			CourseDates:      design.CourseDates,
			InstructorName:   instructor,
			Design:           design,
			AllowPublicPDF:   prf.AllowPublicPDF,
			CreatedAt:        now,
			CreatedBy:        user,
		}
		year := now.Year()
		if len(prf.ReferenceDateISO) >= 4 {
			if y, err := strconv.Atoi(prf.ReferenceDateISO[:4]); err == nil && y >= 2000 {
				year = y
			}
		}
		recs := prf.Recipients
		if len(recs) == 0 {
			recs = []ParsedRow{{Name: "Participante Exemplo"}}
		}
		var createdCerts []Certificate
		for _, rec := range recs {
			rName := strings.TrimSpace(rec.Name)
			if rName == "" {
				continue
			}
			cert := Certificate{
				ID:             newID("cert"),
				BatchID:        batch.ID,
				Code:           generateCertCode("CI", year),
				RecipientName:  rName,
				RecipientDoc:   strings.TrimSpace(rec.Doc),
				RecipientPhone: strings.TrimSpace(rec.Phone),
				Workload:       envOrValue(rec.Workload, batch.Workload),
				Notes:          strings.TrimSpace(rec.Notes),
				Status:         "valid",
				IssuedAt:       now,
			}
			cert.SHA256 = computeCertHash(batch, cert)
			createdCerts = append(createdCerts, cert)
		}
		a.store.data.Batches = append(a.store.data.Batches, batch)
		a.store.data.Certificates = append(a.store.data.Certificates, createdCerts...)
		prf.Status = "produced"
		prf.ProducedBatchID = batch.ID
		_ = a.store.saveLocked()
		a.store.mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{"batch": batch, "certificates": createdCerts})
		return
	}

	if r.Method == http.MethodDelete {
		a.store.mu.Lock()
		defer a.store.mu.Unlock()
		for i, p := range a.store.data.Proofs {
			if p.ID == id {
				a.store.data.Proofs = append(a.store.data.Proofs[:i], a.store.data.Proofs[i+1:]...)
				_ = a.store.saveLocked()
				writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
				return
			}
		}
		writeErr(w, http.StatusNotFound, "prova não encontrada")
		return
	}
	writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
}

func (a *App) handlePublicProof(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/public/proof/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, http.StatusBadRequest, "token de prova inválido")
		return
	}
	tok := parts[0]

	if len(parts) == 1 && r.Method == http.MethodGet {
		a.store.mu.RLock()
		var found *Proof
		for i := range a.store.data.Proofs {
			if a.store.data.Proofs[i].Token == tok {
				cp := a.store.data.Proofs[i]
				found = &cp
				break
			}
		}
		a.store.mu.RUnlock()
		if found == nil {
			writeErr(w, http.StatusNotFound, "link de aprovação não encontrado")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"proof": found, "app_url": a.cfg.AppURL})
		return
	}

	if len(parts) == 2 && parts[1] == "action" && r.Method == http.MethodPost {
		var req struct {
			Action       string `json:"action"` // "approve", "revert", "reject_option", "comment", "reject_all"
			OptionID     string `json:"option_id"`
			ApproverName string `json:"approver_name"`
			CommentText  string `json:"comment_text"`
			Rejected     bool   `json:"rejected"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "JSON inválido")
			return
		}
		a.store.mu.Lock()
		defer a.store.mu.Unlock()
		var prf *Proof
		for i := range a.store.data.Proofs {
			if a.store.data.Proofs[i].Token == tok {
				prf = &a.store.data.Proofs[i]
				break
			}
		}
		if prf == nil {
			writeErr(w, http.StatusNotFound, "link de aprovação não encontrado")
			return
		}
		if prf.Status == "produced" || prf.Status == "sent_to_production" {
			writeErr(w, http.StatusConflict, "este modelo já foi aprovado e enviado para a produção")
			return
		}
		now := time.Now()
		switch req.Action {
		case "approve":
			name := strings.TrimSpace(req.ApproverName)
			if len(name) < 3 {
				writeErr(w, http.StatusBadRequest, "informe seu nome completo para aprovar")
				return
			}
			validOpt := false
			for i := range prf.Options {
				if prf.Options[i].ID == req.OptionID {
					validOpt = true
					prf.Options[i].Rejected = false
					break
				}
			}
			if !validOpt {
				writeErr(w, http.StatusBadRequest, "modelo inválido")
				return
			}
			prf.Status = "approved"
			prf.ApprovedOptionID = req.OptionID
			prf.ApprovedBy = name
			prf.ApprovedAt = &now
			prf.ApprovalSHA256 = sha256Hex(fmt.Sprintf("%s|%s|%s|%s", prf.Token, req.OptionID, name, now.UTC().Format(time.RFC3339)))

		case "send_to_production":
			if prf.Status != "approved" || prf.ApprovedOptionID == "" {
				writeErr(w, http.StatusBadRequest, "aprove um modelo antes de enviar para a produção")
				return
			}
			prf.Status = "sent_to_production"
			prf.SentAt = &now

		case "revert":
			prf.Status = "pending"
			prf.ApprovedOptionID = ""
			prf.ApprovedBy = ""
			prf.ApprovedAt = nil
			prf.ApprovalSHA256 = ""

		case "reject_option":
			for i := range prf.Options {
				if prf.Options[i].ID == req.OptionID {
					prf.Options[i].Rejected = req.Rejected
					break
				}
			}

		case "comment":
			txt := strings.TrimSpace(req.CommentText)
			if txt == "" {
				writeErr(w, http.StatusBadRequest, "escreva um comentário")
				return
			}
			// Enforce single commented model per proof (replaces previous comment)
			prf.CommentOptionID = req.OptionID
			prf.CommentText = txt
			prf.CommentBy = envOrValue(req.ApproverName, prf.ApproverNameHint)
			prf.CommentAt = &now

		case "reject_all":
			name := strings.TrimSpace(req.ApproverName)
			txt := strings.TrimSpace(req.CommentText)
			if len(name) < 3 || txt == "" {
				writeErr(w, http.StatusBadRequest, "informe seu nome completo e o motivo da reprovação")
				return
			}
			prf.Status = "rejected_all"
			prf.ApprovedOptionID = ""
			prf.ApprovedBy = name
			prf.ApprovedAt = &now
			prf.ApprovalSHA256 = sha256Hex(fmt.Sprintf("%s|REJECT_ALL|%s|%s", prf.Token, name, now.UTC().Format(time.RFC3339)))
			prf.CommentOptionID = ""
			prf.CommentText = txt
			prf.CommentBy = name
			prf.CommentAt = &now

		default:
			writeErr(w, http.StatusBadRequest, "ação inválida")
			return
		}
		_ = a.store.saveLocked()
		writeJSON(w, http.StatusOK, map[string]any{"proof": *prf, "app_url": a.cfg.AppURL})
		return
	}
	writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
}


func (a *App) handleDraft(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		a.store.mu.RLock()
		d := a.store.data.Draft
		a.store.mu.RUnlock()
		if d == nil {
			writeJSON(w, http.StatusOK, map[string]any{"draft": nil})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"draft": d})
	case http.MethodPost:
		var req StudioDraft
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "JSON inválido")
			return
		}
		req.UpdatedAt = time.Now()
		a.store.mu.Lock()
		a.store.data.Draft = &req
		err := a.store.saveLocked()
		a.store.mu.Unlock()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "erro ao salvar rascunho")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "draft": req})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "método não permitido")
	}
}

func main() {
	cfg := loadConfig()
	store, err := newStore(cfg)
	if err != nil {
		log.Fatalf("falha ao inicializar banco: %v", err)
	}
	app := &App{cfg: cfg, store: store}
	mux := http.NewServeMux()

	mux.HandleFunc("/health", app.handleHealth)
	mux.HandleFunc("/manifest.json", app.serveStaticPWA("manifest.json", "application/manifest+json"))
	mux.HandleFunc("/sw.js", app.serveStaticPWA("sw.js", "application/javascript"))
	mux.HandleFunc("/favicon.svg", app.serveStaticPWA("favicon.svg", "image/svg+xml"))
	mux.HandleFunc("/icon-192.png", app.serveStaticPWA("icon-192.png", "image/png"))
	mux.HandleFunc("/icon-512.png", app.serveStaticPWA("icon-512.png", "image/png"))
	mux.HandleFunc("/apple-touch-icon.png", app.serveStaticPWA("apple-touch-icon.png", "image/png"))
	mux.HandleFunc("/api/capabilities", app.handleCapabilities)
	mux.HandleFunc("/api/auth/login", app.handleLogin)
	mux.HandleFunc("/api/auth/register", app.handleRegister)
	mux.HandleFunc("/api/auth/logout", app.handleLogout)
	mux.HandleFunc("/api/public/cert/", app.handlePublicCertificateLookup)
	mux.HandleFunc("/api/public/batch/", app.handlePublicBatch)
	mux.HandleFunc("/api/public/proof/", app.handlePublicProof)
	mux.HandleFunc("/api/pdf/build", app.handleBuildSinglePDF)
	mux.HandleFunc("/assets/", app.handleServeAssetFile)
	mux.HandleFunc("/d/", app.handlePublicDownloadExport)

	mux.HandleFunc("/api/assets", app.requireAuth(app.handleAssets))
	mux.HandleFunc("/api/assets/", app.requireAuth(app.handleAssetDelete))
	mux.HandleFunc("/api/backgrounds/generate", app.requireAuth(app.handleGenerateBackgroundAI))
	mux.HandleFunc("/api/import/parse", app.requireAuth(app.handleImportParse))
	mux.HandleFunc("/api/templates", app.requireAuth(app.handleTemplates))
	mux.HandleFunc("/api/templates/", app.requireAuth(app.handleTemplateDelete))
	mux.HandleFunc("/api/batches", app.requireAuth(app.handleBatches))
	mux.HandleFunc("/api/batches/", app.requireAuth(app.handleBatchDetail))
	mux.HandleFunc("/api/proofs", app.requireAuth(app.handleProofs))
	mux.HandleFunc("/api/proofs/", app.requireAuth(app.handleProofDetail))
	mux.HandleFunc("/api/draft", app.requireAuth(app.handleDraft))
	mux.HandleFunc("/api/certificates/", app.requireAuth(app.handleCertificateActions))
	mux.HandleFunc("/", app.serveIndex)

	addr := ":" + cfg.Port
	log.Printf("Studio Cert iniciado em %s (DATA_DIR=%s, APP_URL=%s)", addr, cfg.DataDir, cfg.AppURL)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 15 * time.Second, ReadTimeout: 120 * time.Second, WriteTimeout: 180 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("erro no servidor HTTP: %v", err)
	}
}
