package cli

import (
	"maps"
	"slices"
	"strings"
)

// Shell completion. Each script is a thin shim that hands the words typed so
// far to the hidden `souk __complete` and offers what it prints, one candidate
// per line: the commands, verbs and flags come from the same `commands` table
// the parser and the help read, and the names from the descriptor of the
// project the completion runs in. Nothing is duplicated into the scripts.

var completionScripts = map[string]string{
	"bash": `# bash completion for souk. Load it with: eval "$(souk completion bash)"
_souk() {
    local cur=${COMP_WORDS[COMP_CWORD]}
    local words=("${COMP_WORDS[@]:1:COMP_CWORD-1}")
    local IFS=$'\n'
    COMPREPLY=($(compgen -W "$(souk __complete "${words[@]}" 2>/dev/null)" -- "$cur"))
}
complete -o default -F _souk souk
`,
	"zsh": `#compdef souk
# zsh completion for souk. Load it with: source <(souk completion zsh),
# or save it as _souk in a directory on $fpath.
_souk() {
    local -a candidates
    candidates=("${(@f)$(souk __complete "${(@)words[2,CURRENT-1]}" 2>/dev/null)}")
    candidates=(${candidates:#})
    if (( ${#candidates} )); then
        compadd -a candidates
    else
        _files
    fi
}
if [ "$funcstack[1]" = "_souk" ]; then
    _souk "$@"
else
    compdef _souk souk
fi
`,
	"fish": `# fish completion for souk. Load it with: souk completion fish | source
function __souk_complete
    set -l words (commandline -opc)
    set -e words[1]
    set -l out (souk __complete $words 2>/dev/null)
    if test (count $out) -gt 0
        printf '%s\n' $out
    else
        __fish_complete_path (commandline -ct)
    end
end
complete -c souk -f -a '(__souk_complete)'
`,
}

func runCompletion(g Globals, args []string, r *Reporter) error {
	if len(args) != 1 {
		return errf(ExitConfig, "invalid-argument", "completion takes one shell: zsh, bash or fish")
	}
	script, ok := completionScripts[args[0]]
	if !ok {
		return errf(ExitConfig, "invalid-argument", "no completion for %s: the shells are zsh, bash and fish", args[0])
	}
	r.SetData(struct {
		Shell  string `json:"shell"`
		Script string `json:"script"`
	}{args[0], script})
	r.Printf("%s", strings.TrimRight(script, "\n"))
	return nil
}

// nameVerbs are the verbs whose arguments are names the descriptor declares.
var nameVerbs = map[string]bool{"rm": true, "update": true, "info": true}

// groupTypes maps a group command to the resource type its names are of.
var groupTypes = map[string]string{
	"skills": TypeSkill, "rules": TypeRule, "plugins": TypePlugin, "bundles": TypeBundle,
}

// completions answers `souk __complete <words>`: the candidates for the word
// after words. A shell filters them by the prefix typed, so every candidate of
// the position is returned. A word that is a flag's value gets none, and the
// shell falls back to file names.
func completions(words []string) []string {
	if n := len(words); n > 0 && words[n-1] == "-C" {
		return nil
	}
	g, rest, err := parseGlobals(words)
	if err != nil {
		return nil
	}
	globals := flagNames(globalFlags)
	if len(rest) == 0 {
		return append(append(slices.Sorted(maps.Keys(commands)), "help"), globals...)
	}
	name := rest[0]
	cmd, ok := commands[name]
	if !ok {
		return nil
	}
	flags, verb := cmd.flags, ""
	if len(cmd.subs) > 0 {
		if len(rest) == 1 {
			var out []string
			for _, s := range cmd.subs {
				out = append(out, s.name)
			}
			return append(out, globals...)
		}
		sub, ok := cmd.subcommand(rest[1])
		if !ok {
			return nil
		}
		flags, verb = sub.flags, sub.name
	}
	last := words[len(words)-1]
	for _, f := range flags {
		if f.Arg != "" && slices.Contains(flagNames([]flag{f}), last) {
			return nil
		}
	}
	var out []string
	switch {
	case len(cmd.subs) == 0 && name == "update":
		out = declaredNames(g, "")
	case name == "completion" && len(rest) == 1:
		out = slices.Sorted(maps.Keys(completionScripts))
	case name == "registry" && verb == "rm":
		out = declaredAliases(g)
	case name == "harnesses" && verb == "add":
		out = harnessNames()
	case name == "harnesses" && verb == "rm":
		out = machineHarnesses(g)
	case groupTypes[name] != "" && nameVerbs[verb]:
		out = declaredNames(g, groupTypes[name])
	}
	out = slices.DeleteFunc(out, func(n string) bool { return slices.Contains(rest, n) })
	return append(append(out, flagNames(flags)...), globals...)
}

// flagNames spells every flag out, the short and the long form apart.
func flagNames(flags []flag) []string {
	var out []string
	for _, f := range flags {
		out = append(out, strings.Split(f.Name, ", ")...)
	}
	return out
}

// declaredNames are the names of the resources of typ ("" for every type) the
// descriptor declares, globs resolved from the lock when there is one. A
// project that cannot be read completes no names.
func declaredNames(g Globals, typ string) []string {
	d, err := loadProject(g)
	if err != nil {
		return nil
	}
	lock, err := LoadLock(d.Root)
	if err != nil {
		return nil
	}
	res, err := d.ResourcesOf(lock)
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range res {
		if (typ == "" || r.Type == typ) && !slices.Contains(out, r.Name) {
			out = append(out, r.Name)
		}
	}
	slices.Sort(out)
	return out
}

func machineHarnesses(g Globals) []string {
	d, err := loadProject(g)
	if err != nil {
		return nil
	}
	var out []string
	for _, h := range d.Harnesses {
		out = append(out, h.name)
	}
	return out
}

func declaredAliases(g Globals) []string {
	d, err := loadProject(g)
	if err != nil {
		return nil
	}
	return slices.Sorted(maps.Keys(d.Registries))
}
