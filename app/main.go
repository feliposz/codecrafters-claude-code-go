package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"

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

	availableTools := getAvailableTools()

	messageHistory := []openai.ChatCompletionMessageParamUnion{
		{
			OfUser: &openai.ChatCompletionUserMessageParam{
				Content: openai.ChatCompletionUserMessageParamContentUnion{
					OfString: openai.String(prompt),
				},
			},
		},
	}

	client := openai.NewClient(option.WithAPIKey(apiKey), option.WithBaseURL(baseUrl))

	shouldStop := false
	const LOOP_LIMIT = 10

	for range LOOP_LIMIT {
		if shouldStop {
			break
		}
		resp, err := client.Chat.Completions.New(context.Background(),
			openai.ChatCompletionNewParams{
				Model:    "anthropic/claude-haiku-4.5",
				Messages: messageHistory,
				Tools:    availableTools,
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
				fmt.Println(resp.Choices[0].Message.Content)
				shouldStop = true
				break
			}
			messageHistory = append(messageHistory, openai.ChatCompletionMessageParamUnion{
				OfAssistant: choice.Message.ToParam().OfAssistant,
			})
			for _, toolCall := range choice.Message.ToolCalls {
				if toolCall.Type != "function" {
					panic("type not implemented")
				}
				var result string
				switch toolCall.Function.Name {
				case "Read":
					result, err = handleReadTool(toolCall.Function.Arguments)
				case "Write":
					result, err = handleWriteTool(toolCall.Function.Arguments)
				case "Bash":
					result, err = handleBashTool(toolCall.Function.Arguments)
				default:
					panic("function not implemented")
				}
				if err != nil {
					panic(err)
				}

				messageHistory = append(messageHistory, openai.ChatCompletionMessageParamUnion{
					OfTool: &openai.ChatCompletionToolMessageParam{
						Content: openai.ChatCompletionToolMessageParamContentUnion{
							OfString: openai.String(result),
						},
						ToolCallID: toolCall.ID,
					},
				})
			}
			if choice.FinishReason == "stop" {
				shouldStop = true
				break
			}
		}
	}
}

func getAvailableTools() []openai.ChatCompletionToolUnionParam {
	return []openai.ChatCompletionToolUnionParam{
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
		openai.ChatCompletionFunctionTool(
			shared.FunctionDefinitionParam{
				Name:        "Write",
				Description: param.NewOpt("Write content to a file"),
				Parameters: shared.FunctionParameters{
					"type": "object",
					"properties": map[string]any{
						"file_path": map[string]any{
							"type":        "string",
							"description": "The path to the file to write to",
						},
						"content": map[string]any{
							"type":        "string",
							"description": "The content to write to the file",
						},
					},
					"required": []string{"file_path", "content"},
				},
			},
		),
		openai.ChatCompletionFunctionTool(
			shared.FunctionDefinitionParam{
				Name:        "Bash",
				Description: param.NewOpt("Execute a shell command"),
				Parameters: shared.FunctionParameters{
					"type": "object",
					"properties": map[string]any{
						"command": map[string]any{
							"type":        "string",
							"description": "The command to execute",
						},
					},
					"required": []string{"command"},
				},
			},
		),
	}
}

type ReadArguments struct {
	FilePath string `json:"file_path"`
}

func handleReadTool(arguments string) (string, error) {
	var args ReadArguments
	err := json.Unmarshal([]byte(arguments), &args)
	if err != nil {
		return "", err
	}
	content, err := os.ReadFile(args.FilePath)
	if err != nil {
		return "", err
	}
	return string(content), err
}

type WriteArguments struct {
	FilePath string `json:"file_path"`
	Content  string `json:"content"`
}

func handleWriteTool(arguments string) (string, error) {
	var args WriteArguments
	err := json.Unmarshal([]byte(arguments), &args)
	if err != nil {
		panic(err)
	}
	err = os.WriteFile(args.FilePath, []byte(args.Content), 0o644)
	if err != nil {
		panic(err)
	}
	return args.Content, nil
}

type BashArguments struct {
	Command string `json:"command"`
}

func handleBashTool(arguments string) (string, error) {
	var args BashArguments
	err := json.Unmarshal([]byte(arguments), &args)
	if err != nil {
		panic(err)
	}
	cmd := exec.Command("sh", "-c", args.Command)
	output, err := cmd.CombinedOutput()
	return string(output), err
}
