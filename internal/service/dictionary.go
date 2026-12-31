package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/username/engcoach/internal/service/llm"
)

var ErrWordNotFound = errors.New("kata tidak ditemukan")

type DictEntry struct {
	Word         string   `json:"word"`
	Phonetic     string   `json:"phonetic"`
	PartOfSpeech string   `json:"part_of_speech"`
	DefinitionEN string   `json:"definition_en"`
	DefinitionID string   `json:"definition_id"`
	Examples     []string `json:"examples"`
	Synonyms     []string `json:"synonyms"`
	WordFamily   []string `json:"word_family"`
	Cached       bool     `json:"cached"`
}

type DictionaryService struct {
	db         *pgxpool.Pool
	llm        llm.Client
	httpClient *http.Client
}

func NewDictionaryService(db *pgxpool.Pool, llmClient llm.Client) *DictionaryService {
	return &DictionaryService{
		db:  db,
		llm: llmClient,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

type dictAPIRawEntry struct {
	Word      string `json:"word"`
	Phonetic  string `json:"phonetic"`
	Phonetics []struct {
		Text string `json:"text"`
	} `json:"phonetics"`
	Meanings []struct {
		PartOfSpeech string   `json:"partOfSpeech"`
		Synonyms     []string `json:"synonyms"`
		Definitions  []struct {
			Definition string   `json:"definition"`
			Synonyms   []string `json:"synonyms"`
		} `json:"definitions"`
	} `json:"meanings"`
}

type llmDictEnrichment struct {
	PartOfSpeech string   `json:"part_of_speech"`
	DefinitionEN string   `json:"definition_en"`
	DefinitionID string   `json:"definition_id"`
	Examples     []string `json:"examples"`
	Synonyms     []string `json:"synonyms"`
	WordFamily   []string `json:"word_family"`
}

func (s *DictionaryService) Lookup(ctx context.Context, rawWord string) (*DictEntry, error) {
	// 1. Normalisasi kunci pencarian agar "Hello", "hello", dan " HELLO " berbagi 1 cache
	word := strings.ToLower(strings.TrimSpace(rawWord))
	if word == "" {
		return nil, ErrWordNotFound
	}

	// 2. Cek PostgreSQL dictionary_cache terlebih dahulu (0 LLM call)
	var cachedPayload []byte
	err := s.db.QueryRow(ctx, `SELECT payload FROM dictionary_cache WHERE word = $1`, word).Scan(&cachedPayload)
	if err == nil && len(cachedPayload) > 0 {
		var cached DictEntry
		if unmarshalErr := json.Unmarshal(cachedPayload, &cached); unmarshalErr == nil {
			cached.Cached = true
			return &cached, nil
		}
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("gagal membaca cache kamus: %w", err)
	}

	// 3. Cache miss -> Ambil definisi & fonetik dasar dari Free Dictionary API
	apiURL := "https://api.dictionaryapi.dev/api/v2/entries/en/" + url.PathEscape(word)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, fmt.Errorf("gagal membuat request dictionary API: %w", err)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gagal menghubungi dictionary API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrWordNotFound
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("dictionary API error: status %d", resp.StatusCode)
	}

	var rawEntries []dictAPIRawEntry
	if err := json.NewDecoder(resp.Body).Decode(&rawEntries); err != nil || len(rawEntries) == 0 {
		return nil, ErrWordNotFound
	}

	first := rawEntries[0]
	phonetic := strings.TrimSpace(first.Phonetic)
	if phonetic == "" {
		for _, p := range first.Phonetics {
			if strings.TrimSpace(p.Text) != "" {
				phonetic = strings.TrimSpace(p.Text)
				break
			}
		}
	}

	var partOfSpeech, defEN string
	synMap := make(map[string]bool)
	for _, m := range first.Meanings {
		if partOfSpeech == "" && m.PartOfSpeech != "" {
			partOfSpeech = m.PartOfSpeech
		}
		for _, syn := range m.Synonyms {
			synMap[syn] = true
		}
		for _, d := range m.Definitions {
			if defEN == "" && d.Definition != "" {
				defEN = d.Definition
			}
			for _, syn := range d.Synonyms {
				synMap[syn] = true
			}
		}
	}

	if defEN == "" {
		return nil, ErrWordNotFound
	}

	// 4. Panggil LLM 1x untuk terjemahan Indonesia + 3 contoh kalimat + word family
	msgs := []llm.ChatMessage{
		{
			Role:    "system",
			Content: "You are an English-Indonesian lexicographer. Return STRICT JSON only.",
		},
		{
			Role: "user",
			Content: fmt.Sprintf(`Explain the English word "%s" for an Indonesian learner, using the meaning that is most common in everyday modern English today. Ignore rare, archaic and dialect meanings. All fields must describe that same meaning.
Return STRICT JSON with this exact schema:
{
  "part_of_speech": "noun|verb|adjective|adverb|...",
  "definition_en": "short, simple English definition",
  "definition_id": "concise natural Indonesian meaning",
  "examples": ["natural sentence 1 using %s", "natural sentence 2 using %s", "natural sentence 3 using %s"],
  "synonyms": ["up to 5 common synonyms"],
  "word_family": ["related forms like noun/verb/adj/adv"]
}`, word, word, word, word),
		},
	}

	var enriched llmDictEnrichment
	if err := s.llm.ChatJSON(ctx, msgs, &enriched); err != nil {
		return nil, fmt.Errorf("gagal memperkaya definisi dengan LLM: %w", err)
	}

	if strings.TrimSpace(enriched.DefinitionEN) != "" && strings.TrimSpace(enriched.PartOfSpeech) != "" {
		defEN = strings.TrimSpace(enriched.DefinitionEN)
		partOfSpeech = strings.TrimSpace(enriched.PartOfSpeech)
	}
	// Sinonim dari kamus mentah mencampur semua arti; pakai hanya bila AI tidak memberi sinonim.
	if len(enriched.Synonyms) > 0 {
		synMap = make(map[string]bool)
	}
	for _, syn := range enriched.Synonyms {
		if strings.TrimSpace(syn) != "" {
			synMap[strings.TrimSpace(syn)] = true
		}
	}
	synonyms := make([]string, 0, len(synMap))
	for syn := range synMap {
		synonyms = append(synonyms, syn)
		if len(synonyms) >= 6 {
			break
		}
	}

	if enriched.Examples == nil {
		enriched.Examples = []string{}
	}
	if enriched.WordFamily == nil {
		enriched.WordFamily = []string{}
	}

	entry := &DictEntry{
		Word:         word,
		Phonetic:     phonetic,
		PartOfSpeech: partOfSpeech,
		DefinitionEN: defEN,
		DefinitionID: strings.TrimSpace(enriched.DefinitionID),
		Examples:     enriched.Examples,
		Synonyms:     synonyms,
		WordFamily:   enriched.WordFamily,
		Cached:       false,
	}

	// 5. Simpan hasil ke dictionary_cache agar pencarian berikutnya oleh user mana pun gratis & instan
	if payloadBytes, err := json.Marshal(entry); err == nil {
		_, _ = s.db.Exec(ctx, `
            INSERT INTO dictionary_cache (word, payload, updated_at)
            VALUES ($1, $2, NOW())
            ON CONFLICT (word) DO UPDATE
            SET payload = EXCLUDED.payload, updated_at = NOW()
        `, word, payloadBytes)
	}

	return entry, nil
}

type SavedVocabItem struct {
	ID           int64    `json:"id"`
	Word         string   `json:"word"`
	Phonetic     string   `json:"phonetic"`
	PartOfSpeech string   `json:"part_of_speech"`
	DefinitionEN string   `json:"definition_en"`
	DefinitionID string   `json:"definition_id"`
	Examples     []string `json:"examples"`
	Synonyms     []string `json:"synonyms"`
	WordFamily   []string `json:"word_family"`
	CreatedAt    string   `json:"created_at"`
}

func (s *DictionaryService) SaveWord(ctx context.Context, userID int64, item SavedVocabItem) (*SavedVocabItem, error) {
	if s.db == nil || userID <= 0 {
		return nil, errors.New("database tidak tersedia")
	}
	word := strings.ToLower(strings.TrimSpace(item.Word))
	if word == "" {
		return nil, errors.New("kata wajib diisi")
	}
	if item.PartOfSpeech == "" {
		item.PartOfSpeech = "vocabulary"
	}
	if item.Examples == nil {
		item.Examples = []string{}
	}
	if item.Synonyms == nil {
		item.Synonyms = []string{}
	}
	if item.WordFamily == nil {
		item.WordFamily = []string{word}
	}

	exJSON, _ := json.Marshal(item.Examples)
	synJSON, _ := json.Marshal(item.Synonyms)
	wfJSON, _ := json.Marshal(item.WordFamily)

	var createdAt time.Time
	err := s.db.QueryRow(ctx, `
        INSERT INTO user_vocabulary (user_id, word, phonetic, part_of_speech, definition_en, definition_id, examples, synonyms, word_family)
        VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9::jsonb)
        ON CONFLICT (user_id, word) DO UPDATE SET
            phonetic = EXCLUDED.phonetic,
            part_of_speech = EXCLUDED.part_of_speech,
            definition_en = EXCLUDED.definition_en,
            definition_id = EXCLUDED.definition_id,
            examples = EXCLUDED.examples,
            synonyms = EXCLUDED.synonyms,
            word_family = EXCLUDED.word_family
        RETURNING id, created_at
    `, userID, word, strings.TrimSpace(item.Phonetic), strings.TrimSpace(item.PartOfSpeech),
		strings.TrimSpace(item.DefinitionEN), strings.TrimSpace(item.DefinitionID),
		string(exJSON), string(synJSON), string(wfJSON)).Scan(&item.ID, &createdAt)
	if err != nil {
		return nil, fmt.Errorf("gagal menyimpan kosakata: %w", err)
	}

	if item.DefinitionID = strings.TrimSpace(item.DefinitionID); item.DefinitionID != "" {
		example := ""
		if len(item.Examples) > 0 {
			example = item.Examples[0]
		}
		if err := addVocabCard(ctx, s.db, userID, item.DefinitionID, word, example); err != nil {
			return nil, err
		}
	}

	item.Word = word
	item.CreatedAt = createdAt.Format(time.RFC3339)
	return &item, nil
}

func (s *DictionaryService) ListSavedWords(ctx context.Context, userID int64) ([]SavedVocabItem, error) {
	if s.db == nil || userID <= 0 {
		return []SavedVocabItem{}, nil
	}
	rows, err := s.db.Query(ctx, `
        SELECT id, word, phonetic, part_of_speech, definition_en, definition_id, examples, synonyms, word_family, created_at
        FROM user_vocabulary
        WHERE user_id = $1
        ORDER BY created_at DESC
        LIMIT 200
    `, userID)
	if err != nil {
		return nil, fmt.Errorf("gagal memuat kosakata tersimpan: %w", err)
	}
	defer rows.Close()

	list := make([]SavedVocabItem, 0)
	for rows.Next() {
		var it SavedVocabItem
		var exRaw, synRaw, wfRaw []byte
		var createdAt time.Time
		if err := rows.Scan(&it.ID, &it.Word, &it.Phonetic, &it.PartOfSpeech, &it.DefinitionEN, &it.DefinitionID, &exRaw, &synRaw, &wfRaw, &createdAt); err != nil {
			continue
		}
		_ = json.Unmarshal(exRaw, &it.Examples)
		_ = json.Unmarshal(synRaw, &it.Synonyms)
		_ = json.Unmarshal(wfRaw, &it.WordFamily)
		it.CreatedAt = createdAt.Format(time.RFC3339)
		list = append(list, it)
	}
	return list, nil
}
