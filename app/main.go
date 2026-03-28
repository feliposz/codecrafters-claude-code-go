package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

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

	availableTools := []openai.ChatCompletionToolUnionParam{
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
	const LIMIT = 10

	for range LIMIT {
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
				if toolCall.Type == "function" {
					if toolCall.Function.Name == "Read" {
						var args map[string]interface{}
						err := json.Unmarshal([]byte(toolCall.Function.Arguments), &args)
						if err != nil {
							panic(err)
						}
						file_path := args["file_path"].(string)
						content, err := os.ReadFile(file_path)
						if err != nil {
							panic(err)
						}
						fmt.Fprintln(os.Stderr, string(content))
						messageHistory = append(messageHistory, openai.ChatCompletionMessageParamUnion{
							OfTool: &openai.ChatCompletionToolMessageParam{
								Content: openai.ChatCompletionToolMessageParamContentUnion{
									OfString: openai.String(string(content)),
								},
								ToolCallID: toolCall.ID,
							},
						})
					} else if toolCall.Function.Name == "Write" {
						var args map[string]interface{}
						err := json.Unmarshal([]byte(toolCall.Function.Arguments), &args)
						if err != nil {
							panic(err)
						}
						file_path := args["file_path"].(string)
						content := args["content"].(string)
						err = os.WriteFile(file_path, []byte(content), 0o777)
						if err != nil {
							panic(err)
						}
						messageHistory = append(messageHistory, openai.ChatCompletionMessageParamUnion{
							OfTool: &openai.ChatCompletionToolMessageParam{
								Content: openai.ChatCompletionToolMessageParamContentUnion{
									OfString: openai.String(string(content)),
								},
								ToolCallID: toolCall.ID,
							},
						})
					} else if toolCall.Function.Name == "Bash" {
						var args map[string]interface{}
						err := json.Unmarshal([]byte(toolCall.Function.Arguments), &args)
						if err != nil {
							panic(err)
						}
						command := args["command"].(string)
						commandArgs := strings.Split(command, " ")
						path, err := exec.LookPath(commandArgs[0])
						if err != nil {
							panic(err)
						}
						var cmdStdout strings.Builder
						var cmdStderr strings.Builder
						cmd := exec.Cmd{
							Path:   path,
							Args:   commandArgs,
							Stdout: &cmdStdout,
							Stderr: &cmdStderr,
						}
						fmt.Fprintf(os.Stderr, "%+v\n", cmd)
						err = cmd.Run()
						if err != nil {
							panic(err)
						}

						var result string
						if cmd.ProcessState.Success() {
							result = cmdStdout.String()
						} else {
							result = cmdStderr.String()
						}

						messageHistory = append(messageHistory, openai.ChatCompletionMessageParamUnion{
							OfTool: &openai.ChatCompletionToolMessageParam{
								Content: openai.ChatCompletionToolMessageParamContentUnion{
									OfString: openai.String(result),
								},
								ToolCallID: toolCall.ID,
							},
						})
					} else {
						panic("function not implemented")
					}
				} else {
					panic("type not implemented")
				}
			}
			if choice.FinishReason == "stop" {
				shouldStop = true
				break
			}
		}
		if shouldStop {
			break
		}
	}
}
