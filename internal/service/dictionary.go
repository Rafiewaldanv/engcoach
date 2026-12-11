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
			Content: fmt.Sprintf(`Analyze the English word "%s" (%s: %s).
Return STRICT JSON with this exact schema:
{
  "definition_id": "concise natural Indonesian meaning",
  "examples": ["natural sentence 1 using %s", "natural sentence 2 using %s", "natural sentence 3 using %s"],
  "synonyms": ["up to 5 common synonyms"],
  "word_family": ["related forms like noun/verb/adj/adv"]
}`, word, partOfSpeech, defEN, word, word, word),
		},
	}

	var enriched llmDictEnrichment
	if err := s.llm.ChatJSON(ctx, msgs, &enriched); err != nil {
		return nil, fmt.Errorf("gagal memperkaya definisi dengan LLM: %w", err)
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
