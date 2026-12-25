package main

import (
	"errors"
	"fmt"
	"io"
)

// The completion scripts are static: they name the subcommands of main and the
// flags of capture, search and audit. Keep them in step with those.

const bashCompletion = `# bash completion for sephira
_sephira() {
	local cur=${COMP_WORDS[COMP_CWORD]} prev=${COMP_WORDS[COMP_CWORD-1]} words=""
	COMPREPLY=()
	if [ "$COMP_CWORD" -eq 1 ]; then
		words="mcp serve capture search audit doctor boundary review grants account sync forget export import index link version completion"
	else
		case "${COMP_WORDS[1]} ${prev/#--/-}" in
		"capture -source") words="claude-code codex cursor gemini hermes cline roo windsurf opencode antigravity all" ;;
		"capture -scope" | "search -scope") words="identity work voice preferences projects" ;;
		*" -db" | "capture -checkpoint-dir" | "search -limit" | "search -since" | "search -until") return ;;
		"completion completion") words="bash zsh fish" ;;
		"capture "*) words="-source -scope -db -checkpoint-dir -dry-run" ;;
		"search "*) words="-db -limit -json -scope -since -until" ;;
		"audit "*) words="-json -verify -db" ;;
		esac
	fi
	COMPREPLY=($(compgen -W "$words" -- "$cur"))
}
complete -o default -F _sephira sephira
`

const zshCompletion = `#compdef sephira
# zsh completion for sephira
_sephira() {
	local -a commands
	commands=(
		'mcp:serve MCP over stdio'
		'serve:serve MCP over HTTP'
		'capture:import conversations from coding agents'
		'search:search captured episodes'
		'audit:show or verify the audit log'
		'doctor:check the setup'
		'boundary:manage boundary rules'
		'review:accept or reject proposals'
		'grants:list or revoke grants'
		'account:manage accounts'
		'sync:sync with a server'
		'forget:forget an episode or fact'
		'export:write a bundle'
		'import:read a bundle'
		'index:index episodes'
		'link:link commits to episodes'
		'version:print the version'
		'completion:print a shell completion script'
	)
	if (( CURRENT == 2 )); then
		_describe 'command' commands
		return
	fi
	shift words
	(( CURRENT-- ))
	case $words[1] in
	capture)
		_arguments \
			'-source[source to capture]:source:(claude-code codex cursor gemini hermes cline roo windsurf opencode antigravity all)' \
			'-scope[episode scope]:scope:(identity work voice preferences projects)' \
			'-db[database path]:file:_files' \
			'-checkpoint-dir[checkpoint directory]:directory:_files -/' \
			'-dry-run[count episodes without writing]'
		;;
	search)
		_arguments \
			'-db[database path]:file:_files' \
			'-limit[maximum number of hits]:number:' \
			'-json[output hits as JSON]' \
			'-scope[only episodes in this scope]:scope:(identity work voice preferences projects)' \
			'-since[only episodes at or after this time]:RFC3339 time:' \
			'-until[only episodes at or before this time]:RFC3339 time:' \
			'*:query:'
		;;
	audit)
		_arguments \
			'-json[output rows as JSON]' \
			'-verify[check the hash chain]' \
			'-db[database path]:file:_files'
		;;
	completion)
		_arguments '1:shell:(bash zsh fish)'
		;;
	*)
		_files
		;;
	esac
}
if [ "$funcstack[1]" = "_sephira" ]; then
	_sephira "$@"
else
	compdef _sephira sephira
fi
`

const fishCompletion = `# fish completion for sephira
complete -c sephira -n __fish_use_subcommand -f -a mcp -d 'serve MCP over stdio'
complete -c sephira -n __fish_use_subcommand -f -a serve -d 'serve MCP over HTTP'
complete -c sephira -n __fish_use_subcommand -f -a capture -d 'import conversations from coding agents'
complete -c sephira -n __fish_use_subcommand -f -a search -d 'search captured episodes'
complete -c sephira -n __fish_use_subcommand -f -a audit -d 'show or verify the audit log'
complete -c sephira -n __fish_use_subcommand -f -a doctor -d 'check the setup'
complete -c sephira -n __fish_use_subcommand -f -a boundary -d 'manage boundary rules'
complete -c sephira -n __fish_use_subcommand -f -a review -d 'accept or reject proposals'
complete -c sephira -n __fish_use_subcommand -f -a grants -d 'list or revoke grants'
complete -c sephira -n __fish_use_subcommand -f -a account -d 'manage accounts'
complete -c sephira -n __fish_use_subcommand -f -a sync -d 'sync with a server'
complete -c sephira -n __fish_use_subcommand -f -a forget -d 'forget an episode or fact'
complete -c sephira -n __fish_use_subcommand -f -a export -d 'write a bundle'
complete -c sephira -n __fish_use_subcommand -f -a import -d 'read a bundle'
complete -c sephira -n __fish_use_subcommand -f -a index -d 'index episodes'
complete -c sephira -n __fish_use_subcommand -f -a link -d 'link commits to episodes'
complete -c sephira -n __fish_use_subcommand -f -a version -d 'print the version'
complete -c sephira -n __fish_use_subcommand -f -a completion -d 'print a shell completion script'
complete -c sephira -n '__fish_seen_subcommand_from capture' -o source -x -a 'claude-code codex cursor gemini hermes cline roo windsurf opencode antigravity all' -d 'source to capture'
complete -c sephira -n '__fish_seen_subcommand_from capture search' -o scope -x -a 'identity work voice preferences projects' -d 'episode scope'
complete -c sephira -n '__fish_seen_subcommand_from capture search audit' -o db -r -F -d 'database path'
complete -c sephira -n '__fish_seen_subcommand_from capture' -o checkpoint-dir -r -F -d 'checkpoint directory'
complete -c sephira -n '__fish_seen_subcommand_from capture' -o dry-run -d 'count episodes without writing'
complete -c sephira -n '__fish_seen_subcommand_from search' -o limit -x -d 'maximum number of hits'
complete -c sephira -n '__fish_seen_subcommand_from search audit' -o json -d 'output as JSON'
complete -c sephira -n '__fish_seen_subcommand_from search' -o since -x -d 'only episodes at or after this RFC3339 time'
complete -c sephira -n '__fish_seen_subcommand_from search' -o until -x -d 'only episodes at or before this RFC3339 time'
complete -c sephira -n '__fish_seen_subcommand_from audit' -o verify -d 'check the hash chain'
complete -c sephira -n '__fish_seen_subcommand_from completion' -f -a 'bash zsh fish'
`

func runCompletion(args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: sephira completion <bash|zsh|fish>")
	}
	var script string
	switch args[0] {
	case "bash":
		script = bashCompletion
	case "zsh":
		script = zshCompletion
	case "fish":
		script = fishCompletion
	default:
		return fmt.Errorf("unknown shell %q (want bash, zsh or fish)", args[0])
	}
	_, err := io.WriteString(out, script)
	return err
}
