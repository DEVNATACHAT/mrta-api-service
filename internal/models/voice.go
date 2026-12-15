package models

import "time"

// VoicePostSample represents an anonymized public post sample for Voice Analytics.
type VoicePostSample struct {
	ID              string   `json:"id"`
	Text            string   `json:"text"`
	Date            string   `json:"date"`
	Platform        string   `json:"platform"`
	Line            string   `json:"line"`
	Sentiment       string   `json:"sentiment"` // positive | neutral | negative
	MatchedKeywords []string `json:"matchedKeywords"`
}

// VoiceTopic matches web-portal's SentimentTopic contract.
type VoiceTopic struct {
	ID                   string            `json:"id"`
	Name                 string            `json:"name"`
	CategoryGroup        string            `json:"categoryGroup"`
	PostCount            int               `json:"postCount"`
	PositivePct          int               `json:"positivePct"`
	NeutralPct           int               `json:"neutralPct"`
	NegativePct          int               `json:"negativePct"`
	PositiveCount        int               `json:"positiveCount"`
	NeutralCount         int               `json:"neutralCount"`
	NegativeCount        int               `json:"negativeCount"`
	NetSentiment         int               `json:"netSentiment"`
	SampleQuote          string            `json:"sampleQuote"`
	Summary              string            `json:"summary"`
	DetectedKeywords     []string          `json:"detectedKeywords"`
	ClassificationReason string            `json:"classificationReason"`
	Confidence           string            `json:"confidence"` // สูง | ปานกลาง | ควรตรวจทาน
	ConfidenceNote       string            `json:"confidenceNote"`
	Posts                []VoicePostSample `json:"posts"`
	UpdatedAt            time.Time         `json:"updated_at"`
	UpdatedBy            string            `json:"updated_by,omitempty"`
}

// VoiceSummary matches GET /v1/voice/summary response.
type VoiceSummary struct {
	Period        string `json:"period"`
	Line          string `json:"line"`
	Topic         string `json:"topic"`
	TotalPosts    int    `json:"totalPosts"`
	PositivePct   int    `json:"positivePct"`
	NeutralPct    int    `json:"neutralPct"`
	NegativePct   int    `json:"negativePct"`
	PositiveCount int    `json:"positiveCount"`
	NeutralCount  int    `json:"neutralCount"`
	NegativeCount int    `json:"negativeCount"`
}

// VoiceTopicPatch matches PATCH /v1/voice/topics/{topicId} request body (accepts camelCase or snake_case).
type VoiceTopicPatch struct {
	Name            string `json:"name,omitempty"`
	CategoryGroup   string `json:"categoryGroup,omitempty"`
	CategoryGroupSN string `json:"category_group,omitempty"`
	Confidence      string `json:"confidence,omitempty"`
	ConfidenceNote  string `json:"confidenceNote,omitempty"`
	ConfidenceNotSN string `json:"confidence_note,omitempty"`
	Note            string `json:"note,omitempty"`
}
