package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/packages/param"
	"github.com/openai/openai-go/v3/shared"
)

func main() {
	var prompt string
	flag.StringVar(&prompt, "p", "", "Prompt to send to LLM")
	flag.Parse()

	if prompt == "" {
		panic("Prompt must not be empty")
	}

	apiKey := os.Getenv("OPENROUTER_API_KEY")
	baseUrl := os.Getenv("OPENROUTER_BASE_URL")
	if baseUrl == "" {
		baseUrl = "https://openrouter.ai/api/v1"
	}

	if apiKey == "" {
		panic("Env variable OPENROUTER_API_KEY not found")
	}

	client := openai.NewClient(option.WithAPIKey(apiKey), option.WithBaseURL(baseUrl))
	resp, err := client.Chat.Completions.New(context.Background(),
		openai.ChatCompletionNewParams{
			Model: "anthropic/claude-haiku-4.5",
			Messages: []openai.ChatCompletionMessageParamUnion{
				{
					OfUser: &openai.ChatCompletionUserMessageParam{
						Content: openai.ChatCompletionUserMessageParamContentUnion{
							OfString: openai.String(prompt),
						},
					},
				},
			},
			Tools: []openai.ChatCompletionToolUnionParam{
				openai.ChatCompletionFunctionTool(
					shared.FunctionDefinitionParam{
						Name:        "Read",
						Description: param.NewOpt("Read and return the contents of a file"),
						Parameters: shared.FunctionParameters{
							"type": "object",
							"properties": map[string]any{
								"file_path": map[string]any{
									"type":        "string",
									"description": "The path to the file to read",
								},
							},
							"required": []string{"file_path"},
						},
					},
				),
			},
		},
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if len(resp.Choices) == 0 {
		panic("No choices in response")
	}

	for _, choice := range resp.Choices {
		if len(choice.Message.ToolCalls) == 0 {
			fmt.Print(resp.Choices[0].Message.Content)
		}
		for _, call := range choice.Message.ToolCalls {
			if call.Type == "function" {
				if call.Function.Name == "Read" {
					var args map[string]interface{}
					err := json.Unmarshal([]byte(call.Function.Arguments), &args)
					if err != nil {
						panic(err)
					}
					file_path := args["file_path"].(string)
					content, err := os.ReadFile(file_path)
					if err != nil {
						panic(err)
					}
					fmt.Println(string(content))
				} else {
					panic("function not implemented")
				}
			} else {
				panic("type not implemented")
			}
		}
	}
}
