package config

import (
	"context"
	"os"
)

const DefaultLocalModel = "mistral"

type Config struct {
	Context   context.Context
	External  bool
	Provider  string
	Model     string
	Token     string
	OpenAIKey string
	ServerURL string
	OllaHost  string
	TikaURL   string
}

func FromEnv() Config {

	openAIKey := os.Getenv("OPENAI_API_KEY")
	return Config{
		OpenAIKey: openAIKey,
		Model:     os.Getenv("AI_MODEL"), Token: os.Getenv("AI_SERVER_TOKEN"),
		OllaHost:  os.Getenv("OLLAMA_HOST"),
		ServerURL: os.Getenv("AI_SERVER_URL"),
		TikaURL:   os.Getenv("TIKA_URL"),
	}
}
