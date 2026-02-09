package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/bubbles/textinput"
	"gopkg.in/yaml.v3"
	"github.com/spf13/cobra"
)

const defaultConfigPath = "~/Library/Application Support/rucksack/commands.yaml"

type Command struct {
	Keyword string `yaml:"keyword"`
	Command string `yaml:"command"`
	Help    string `yaml:"help"`
}

type CommandGroup struct {
	Name     string    `yaml:"name"`
	Commands []Command `yaml:"commands"`
}

type Config struct {
	Groups []CommandGroup `yaml:"groups"`
}

func expandHome(path string) (string, error) {
	if path == "" {
		return "", errors.New("empty path")
	}
	if strings.HasPrefix(path, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, path[1:]), nil
	}
	return path, nil
}

func ensureConfigFile(fp string) error {
	dir := filepath.Dir(fp)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	if _, err := os.Stat(fp); os.IsNotExist(err) {
		defaultConfig := Config{
			Groups: []CommandGroup{},
		}
		if err := saveConfig(fp, &defaultConfig); err != nil {
			return fmt.Errorf("could not create default config file: %w", err)
		}
	}
	return nil
}

func loadConfig(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("could not open config file: %w", err)
	}
	defer f.Close()
	decoder := yaml.NewDecoder(f)
	var cfg Config
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("could not decode YAML: %w", err)
	}
	return &cfg, nil
}

func saveConfig(path string, cfg *Config) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	encoder := yaml.NewEncoder(f)
	defer encoder.Close()
	return encoder.Encode(cfg)
}

func groupIndex(cfg *Config, name string) int {
	for i, g := range cfg.Groups {
		if g.Name == name {
			return i
		}
	}
	return -1
}

func deleteCommand(cfg *Config, keyword string) bool {
	keyword = strings.TrimSpace(keyword)
	found := false
	for gi, group := range cfg.Groups {
		newCmds := []Command{}
		for _, cmd := range group.Commands {
			if cmd.Keyword != keyword {
				newCmds = append(newCmds, cmd)
			} else {
				found = true
			}
		}
		cfg.Groups[gi].Commands = newCmds
	}
	return found
}

func printHelp(cfg *Config) {
	fmt.Printf("\nRucksack: the best place to store all of your things.\n\n")
	if len(cfg.Groups) == 0 {
		fmt.Println("No commands defined.")
		return
	}
	for _, group := range cfg.Groups {
		fmt.Printf("%s\n", strings.ToUpper(group.Name))
		cmds := group.Commands
		maxKeyLen := 0
		for _, cmd := range cmds {
			if len(cmd.Keyword) > maxKeyLen {
				maxKeyLen = len(cmd.Keyword)
			}
		}
		format := fmt.Sprintf("  %%-%ds  %%s\n", maxKeyLen)
		for _, cmd := range cmds {
			fmt.Printf(format, cmd.Keyword, cmd.Help)
		}
		fmt.Println()
	}
}

// Bubbletea TUI for create
type formStep int

const (
	stepGroup formStep = iota
	stepKeyword
	stepCommand
	stepHelp
	stepDone
)

type model struct {
	groups    []string
	step      formStep
	inputs    []textinput.Model
	focusIdx  int
	err       error
	completed bool
}

func initialModel(existingGroups []string) model {
	inputs := make([]textinput.Model, 4)
	placeholders := []string{"Group (e.g. WORK, GENERAL)", "Keyword", "Command", "Help"}
	for i := range inputs {
		t := textinput.New()
		t.Placeholder = placeholders[i]
		if i == 0 {
			if len(existingGroups) > 0 {
				t.Placeholder += " (existing: " + strings.Join(existingGroups, ", ") + ")"
			}
			t.Focus()
		}
		inputs[i] = t
	}
	return model{
		groups:   existingGroups,
		step:     stepGroup,
		inputs:   inputs,
		focusIdx: 0,
	}
}

func (m model) Init() tea.Cmd {
	return textinput.Blink
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			return m, tea.Quit
		case "enter":
			if m.focusIdx < len(m.inputs)-1 {
				m.focusIdx++
				m.inputs[m.focusIdx].Focus()
				for i := 0; i < len(m.inputs); i++ {
					if i != m.focusIdx {
						m.inputs[i].Blur()
					}
				}
				m.step++
			} else {
				m.completed = true
				m.step = stepDone
				return m, tea.Quit
			}
		}
	}

	cmds := make([]tea.Cmd, len(m.inputs))
	for i := range m.inputs {
		m.inputs[i], cmds[i] = m.inputs[i].Update(msg)
	}
	return m, tea.Batch(cmds...)
}

func (m model) View() string {
	if m.completed {
		return "Command created! Saving...\n"
	}

	labels := []string{
		"Group:   ",
		"Keyword: ",
		"Command: ",
		"Help:    ",
	}
	s := "Create a new command:\n\n"
	for i, input := range m.inputs {
		cursor := "  "
		if i == m.focusIdx {
			cursor = "→ "
		}
		s += fmt.Sprintf("%s%s%s\n", cursor, labels[i], input.View())
	}
	s += "\n(Press Enter to continue, Esc to quit)\n"
	return s
}

// TUI returns group name and the new command
func runCreateTUI(existingGroups []string) (string, Command, error) {
	m := initialModel(existingGroups)
	finalModel, err := tea.NewProgram(m).Run()
	if err != nil {
		return "", Command{}, err
	}
	mm := finalModel.(model)
	if !mm.completed {
		return "", Command{}, errors.New("command creation cancelled")
	}
	group := mm.inputs[0].Value()
	return group, Command{
		Keyword: mm.inputs[1].Value(),
		Command: mm.inputs[2].Value(),
		Help:    mm.inputs[3].Value(),
	}, nil
}

// Longest prefix match for multi-word keywords
func findCommandByLongestPrefix(cfg *Config, inputWords []string) (matchedCmd *Command, matchedGroup string, keywordWords int) {
	var result *Command
	var groupName string
	maxWords := 0
	for _, group := range cfg.Groups {
		for i := range group.Commands {
			cmd := &group.Commands[i]
			kwWords := strings.Fields(cmd.Keyword)
			if len(kwWords) > len(inputWords) {
				continue
			}
			match := true
			for j := range kwWords {
				if kwWords[j] != inputWords[j] {
					match = false
					break
				}
			}
			if match && len(kwWords) > maxWords {
				maxWords = len(kwWords)
				result = cmd
				groupName = group.Name
			}
		}
	}
	return result, groupName, maxWords
}

func fatalf(format string, args ...interface{}) {
	const red = "\033[31m"
	const reset = "\033[0m"
	fmt.Fprintf(os.Stderr, red+"Error:"+reset+" "+format+"\n", args...)
	os.Exit(1)
}

func main() {
	var configPath string
	var flagEdit bool
	var flagCreate bool
	var flagList bool
	var flagDelete string

	rootCmd := &cobra.Command{
		Use:   "rucksack [keyword] [args...]",
		Short: "Rucksack: the best place to store all of your things.",
		Long: `Usage:
  rucksack [keyword(s)] [args...]    Execute a command by keyword (multi-word supported)
  rucksack --create                  Create a new command
  rucksack --delete "keyword"        Delete a command
  rucksack --edit                    Edit the command YAML file
  rucksack --list                    List all available commands

Options:
  -h, --help                         Show this help message
  --config <path>                    Specify alternate config file location
		`,
		Run: func(cmd *cobra.Command, args []string) {
			// If a management flag is set, handle and exit
			fp, _ := expandHome(configPath)
			cfg, err := loadConfig(fp)
			if err != nil {
				fatalf("Error loading config: %v", err)
			}

			switch {
			case flagEdit:
				editor := os.Getenv("EDITOR")
				if editor == "" {
					editor = "nvim"
				}
				editCmd := exec.Command(editor, fp)
				editCmd.Stdin = os.Stdin
				editCmd.Stdout = os.Stdout
				editCmd.Stderr = os.Stderr
				if err := editCmd.Run(); err != nil {
					fatalf("Failed to launch editor: %v", err)
				}
				fmt.Printf("Finished editing config file %s\n", fp)
				return
			case flagCreate:
				// Gather unique group names
				groupSet := make(map[string]struct{})
				for _, group := range cfg.Groups {
					groupSet[group.Name] = struct{}{}
				}
				var groupNames []string
				for g := range groupSet {
					groupNames = append(groupNames, g)
				}
				group, newCmd, err := runCreateTUI(groupNames)
				if err != nil {
					fatalf("Command creation cancelled or error: %v", err)
				}
				gi := groupIndex(cfg, group)
				if gi >= 0 {
					for _, cmd := range cfg.Groups[gi].Commands {
						if cmd.Keyword == newCmd.Keyword {
							fatalf("A command with keyword \"%s\" already exists in group \"%s\".", newCmd.Keyword, group)
						}
					}
					cfg.Groups[gi].Commands = append(cfg.Groups[gi].Commands, newCmd)
				} else {
					cfg.Groups = append(cfg.Groups, CommandGroup{
						Name:     group,
						Commands: []Command{newCmd},
					})
				}
				if err := saveConfig(fp, cfg); err != nil {
					fatalf("Failed to save config: %v", err)
				}
				fmt.Printf("Created command: %s in group %s\n", newCmd.Keyword, group)
				return
			case flagList:
				printHelp(cfg)
				return
			case flagDelete != "":
				found := deleteCommand(cfg, flagDelete)
				if !found {
					fatalf("No command with keyword: %s", flagDelete)
				}
				if err := saveConfig(fp, cfg); err != nil {
					fatalf("Failed to save config: %v", err)
				}
				fmt.Printf("Deleted command with keyword: %s\n", flagDelete)
				return
			}

			// Otherwise: treat as command execution
			if len(args) < 1 {
				printHelp(cfg)
				return
			}
			inputWords := args
			foundCmd, _, kwLen := findCommandByLongestPrefix(cfg, inputWords)
			if foundCmd == nil {
				fmt.Println("Unknown command: " + strings.Join(inputWords, " "))
				printHelp(cfg)
				os.Exit(1)
			}
			cmdArgs := inputWords[kwLen:]
			fmt.Printf("> %s", foundCmd.Command)
			if len(cmdArgs) > 0 {
				fmt.Printf(" %s", strings.Join(cmdArgs, " "))
			}
			fmt.Println()

			expandedCmd := foundCmd.Command
			if strings.Contains(expandedCmd, "~") {
				home, err := os.UserHomeDir()
				if err == nil {
					expandedCmd = strings.ReplaceAll(expandedCmd, "~", home)
				}
			}
			fullCmd := expandedCmd
			if len(cmdArgs) > 0 {
				fullCmd += " " + strings.Join(cmdArgs, " ")
			}
			c := exec.Command("bash", "-c", fullCmd)
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			c.Stdin = os.Stdin
			if err := c.Run(); err != nil {
				fatalf("Command Failed: %v (cmd: %s)", err, fullCmd)
			}
		},
	}

	rootCmd.PersistentFlags().StringVar(&configPath, "config", defaultConfigPath, "Path to config file")
	rootCmd.Flags().BoolVar(&flagEdit, "edit", false, "Edit the command YAML file")
	rootCmd.Flags().BoolVar(&flagCreate, "create", false, "Create a new command")
	rootCmd.Flags().BoolVar(&flagList, "list", false, "List all available commands")
	rootCmd.Flags().StringVar(&flagDelete, "delete", "", "Delete a command by keyword")

	rootCmd.SilenceUsage = true

	if err := rootCmd.Execute(); err != nil {
		fatalf("%v", err)
	}
}
