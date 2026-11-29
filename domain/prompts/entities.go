package prompts

import "github.com/JaimeStill/capstone-bunrei/client"

type override struct {
	Profile      string
	Stage        client.Stage
	Name         string
	Instructions string
}
