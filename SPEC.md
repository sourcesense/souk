# souk - Specification

Package manager per le risorse riusabili di un progetto: **skills**, **plugins**, **rules**,
**bundles**, componibili in **presets**. Descrittore dichiarativo + lockfile + comando di riconciliazione. Gli
artefatti scaricati sono materializzati per gli **harness** che ogni macchina sceglie (Claude Code,
Codex, Cursor, ...), restano fuori da git salvo `commit: true` e restano di `souk`: chi lavora sul
progetto **deve** usare `souk` per modificarli, oppure dichiararli `unmanaged` e prenderseli in
carico (sezione 3).

- Linguaggio: **Go** (binario singolo, git via CLI o go-git). Niente templating: nessuna risorsa
  viene renderizzata, i file sono copiati byte per byte
- Scope: **sempre progetto**. Nessuna installazione utente/globale: la home dell'utente non viene
  mai scritta, e l'unico comando che legge le directory home degli harness e' `doctor` (sezione 8)

---

## 1. Terminologia

| Termine | Significato |
|---|---|
| **harness** | Strumento di coding AI per cui `souk` scrive risorse: `claude`, `codex`, `cursor`, `copilot`, `opencode`, `gemini`, `devin`, `amp`, o un `custom`. Ogni macchina sceglie i suoi in `.souk/local.yaml` (sezione 2) |
| **skill** | Directory con `SKILL.md` (+ risorse) installata in `<dir>/<name>/` per ogni directory di skill che copre gli harness della macchina (`.claude/skills/`, `.agents/skills/`, ...; sezione 2) |
| **plugin** | Directory con `.claude-plugin/plugin.json`, installata in `.claude/skills/<name>/` con `<name>` = il `name` del `plugin.json`, e caricata da Claude Code come plugin con tutto cio' che porta: skill, hook, mod, server MCP, agent, comandi (sezione 4). Solo per `claude` |
| **rule** | Directory di istruzioni markdown installata intera in `.claude/rules/<name>/`, letta ricorsivamente da Claude Code. Solo per `claude` e per un harness `custom` con `rules:` |
| **bundle** | Un `Taskfile.yaml`, gli script che chiama e le risorse che semina: due zone con due regimi, decise dalla posizione (sezione 4) |
| **preset** | `souk.yaml` parziale pubblicato in un registry: insieme riusabile di skills/plugins/rules/bundles |
| **registry** | Repo git (o path locale) che espone skills/plugins/rules/bundles/presets secondo convenzione: un file marcatore o una cartella |

### Managed, seminato, unmanaged

| | Destinazione | Committato | Gestione |
|---|---|---|---|
| skills | le directory di skill degli harness (sezione 2) | no, salvo `commit: true` | **managed**: cancellabile e ricostruibile da `souk sync` |
| plugins | `.claude/skills/` | no, salvo `commit: true` | **managed** |
| rules | `.claude/rules/` | no, salvo `commit: true` | **managed** |
| bundles | `.souk/bundles/` **e** `<resources_dir>/<name>/` | **si** | **entrambi**: la zona sotto `.souk/` e' managed, quella seminata e' del progetto (sezione 4) |
| unmanaged | le directory di skill e rule degli harness | del progetto | **del progetto**: dichiarate in `souk.yaml` e mai toccate (sezione 3) |
| presets | nessuna: mutano `souk.yaml` | n/a | **nessuna**: macro espanso one-shot (sezione 5) |

Le risorse managed sono un albero **riproducibile**; i file seminati da un bundle sono **codice del
progetto**. Le prime dipendono dagli harness della macchina, quindi restano fuori da git (ADR-0015):
il repository porta solo cio' che e' uguale per tutti - descrittore, lock e bundle - e un clone o un
worktree nuovo lancia `souk sync` una volta. `commit: true` le committa per un ambiente che non
lancia `souk` (sezione 3).

"Managed" e' letterale: `sync` confronta il `digest` di cio' che trova sul filesystem con quello del
lock e, se divergono, **ri-scarica la risorsa dal source e sovrascrive**, senza conferma. Una
modifica a mano dentro `.claude/skills/` o `.claude/rules/` **viene quindi perduta** al `sync`
successivo. Chi ha bisogno di modificare una risorsa la cambia nel registry da cui viene; chi scrive
una risorsa solo per questo progetto la dichiara **`unmanaged:`** (sezione 3) e da quel momento
`souk` non la scrive, non la cancella e non la segnala. Chi sperimenta e basta usa un nome che non
compare nel descrittore, e in quel caso `sync` non lo tocca comunque (sezione 7, orfani).

Il ripristino non ha una sorgente locale autorevole da cui partire: il source e' l'unica copia autorevole di cio' che il lock dichiara. Quindi **`sync` puo'
richiedere rete**, ma solo in caso di drift e solo se la cache di contenuto non copre gia' quella
revisione (sezione 2): albero allineato al lock = no-op offline (sezione 7).

`souk` **non tiene stato di progetto fuori dai file committati**. Tutto cio' che serve a `sync` sta
in `souk.yaml` + `souk.lock` e nell'albero. L'unica cosa su disco fuori dal progetto e' una
**cache**, cancellabile in ogni momento senza conseguenze e mai autorevole: cio' che ne esce e'
usato solo dopo aver ricalcolato il `digest` che il lock dichiara (sezione 2).

---

## 2. Layout dei file nel progetto

```
progetto/
  souk.yaml            # descrittore, committato
  souk.lock            # lockfile, committato
  Taskfile.yaml        # del progetto: souk ci scrive solo il blocco marcato (sezione 4)
  .claude/
    skills/             # skill e plugin per claude: managed, ignorato da git salvo commit: true
    rules/              # rule per claude: managed, ignorato da git salvo commit: true
  .agents/
    skills/             # skill per codex e gli altri harness che la leggono: managed, ignorato
  .souk/
    local.yaml          # l'harness di questa macchina: mai committato
    bundles/            # managed, committato: zona generata dei bundle (sezione 4)
  resources/            # seminata dai bundle, poi del progetto (override: resources_dir)
```

### Harness

Le destinazioni managed dipendono dall'**harness** della macchina, uno solo, scritto in
`.souk/local.yaml` (ADR-0015). Il file e' opzionale e mai committato; assente o vuoto vale
`harness: claude`. Unica chiave `harness`: un nome della tabella o una mappa `custom`. Un nome o una
chiave ignota e' exit 2 con l'elenco dei validi. `souk harness use <nome>` lo cambia e rifiuta di
sostituire una mappa `custom`; `souk harness ls` elenca tutti gli harness e segna quello attivo.

| Nome | Directory di skill (progetto) | Directory di skill (home) | Rules | Plugins |
|---|---|---|---|---|
| `claude` | `.claude/skills` | `~/.claude/skills` | `.claude/rules` | si |
| `codex` | `.agents/skills` | `~/.agents/skills` | saltate | saltati |
| `cursor` | `.agents/skills`, `.claude/skills`, `.cursor/skills` | `~/.cursor/skills`, `~/.agents/skills`, `~/.claude/skills` | saltate | saltati |
| `copilot` | `.agents/skills`, `.claude/skills`, `.github/skills` | `~/.copilot/skills`, `~/.agents/skills` | saltate | saltati |
| `opencode` | `.agents/skills`, `.claude/skills`, `.opencode/skills` | `~/.config/opencode/skills`, `~/.claude/skills`, `~/.agents/skills` | saltate | saltati |
| `gemini` | `.agents/skills`, `.gemini/skills` | `~/.gemini/skills`, `~/.agents/skills` | saltate | saltati |
| `devin` | `.agents/skills`, `.devin/skills` | `~/.config/devin/skills`, `~/.agents/skills` | saltate | saltati |
| `amp` | `.agents/skills`, `.claude/skills` | `~/.config/agents/skills`, `~/.agents/skills`, `~/.claude/skills` | saltate | saltati |

```yaml
harness:
  name: mine                   # custom: nomina le proprie directory
  skills: tools/skills
  rules: tools/rules           # opzionale; senza, le rule sono saltate
```

- Una skill si scrive in una directory che l'harness della macchina legge: `.claude/skills` per
  `claude`, `.agents/skills` per gli altri della tabella.
- Una skill committata si scrive anche nel minor numero di directory che coprono `commit_harnesses`;
  a parita' vince `.agents/skills`, poi `.claude/skills`. `[claude]` -> `.claude/skills`;
  `[claude, opencode]` -> `.claude/skills`; `[claude, codex]` -> entrambe.
- `contribute` legge solo la copia scritta per l'harness della macchina.
- Un plugin si scrive solo se l'harness e' `claude`, in `.claude/skills/<name>/`. Skill e
  plugin condividono quella directory: un plugin e' una directory che porta un `plugin.json`.
- Una rule si scrive solo per `claude` (`.claude/rules/<name>/`) e per un `custom` con `rules:`.
- `sync` stampa una riga per ogni risorsa che l'harness salta (`skipped plugin pstack for codex:
  codex does not load Claude Code plugins`). Una risorsa saltata e'
  comunque risolta e lockata.

### Cosa va in git

`sync` riscrive in `.gitignore` il blocco fra `# souk:begin` e `# souk:end`, calcolato dal solo
descrittore e quindi uguale su ogni macchina:

- per ogni risorsa non committata, il suo path in ogni directory che `souk` puo' scrivere per un
  harness della tabella (`.claude/skills/<name>/`, `.agents/skills/<name>/`, `.claude/rules/<name>/`);
- per ogni risorsa committata, il suo path in quelle directory fuori da quelle che coprono
  `commit_harnesses` (sezione 3);
- `/.souk/local.yaml`.

Crea il file se manca; tutto cio' che sta fuori dai marker sopravvive byte per byte. Le destinazioni
di un harness `custom` vanno in un blocco marcato di `.git/info/exclude`, locale al clone, mai in
`.gitignore`. L'altra eccezione e' `doctor --fix`, che riscrive il blocco di `.gitignore` quando
elenca una risorsa committata, esegue `git rm -r --cached` su una risorsa non committata ancora
tracciata e aggiunge le righe `-text` a `.gitattributes` (sezioni 6 e 8). `sync` non tocca mai
l'indice di git.

`.souk/` porta la stessa regola di `.claude/`: non si edita a mano, il `sync` successivo lo
riscrive. `<resources_dir>/` e' l'opposto - `souk` ci scrive un file solo se manca - e non e' una
destinazione managed. Un registry per path (sezione 3) puo' stare dove vuole l'utente e non viene
creato da `init`.

La root del progetto e' la prima directory con un `souk.yaml` risalendo dalla cwd (come git con
`.git`); `-C` la forza; se non si trova nulla, exit 2.

`add`, `update` e il ripristino di `sync` fanno un clone shallow (`--depth 1` sulla `ref`, poi fetch
del `resolved` se serve) in una directory temporanea, la leggono e la cancellano. L'albero
materializzato che ne ricavano finisce nella cache di contenuto (sotto), dove pero' e' sempre
riverificato contro il `digest` del lock prima di essere usato.

La cache vive in `$XDG_CACHE_HOME/souk` (fuori dal progetto) e ha **due meta' con due regimi di
fiducia diversi**. `--no-cache` le ignora entrambe.

- **Cache di discovery**: gli alberi clonati per `ls -a`, `presets ls -a` e `presets info`, con
  TTL. E' **non verificabile** - nessuno di quei comandi ha un digest atteso contro cui
  confrontarla - quindi nessun comando che scrive la legge, e una sua corruzione puo' produrre al
  massimo una lista sbagliata
- **Cache di contenuto**: gli alberi materializzati, indicizzati per `(source canonico, resolved,
  path)`. E' **verificabile**: il lock porta gia' il `digest` dell'albero materializzato (sezione
  6), quindi `sync` ricalcola il digest di cio' che estrae dalla cache e, se non corrisponde alla
  entry di lock, scarta la voce e ri-clona dal source. Una cache corrotta costa un clone, non un
  albero sbagliato sotto `.claude/`. Non ha TTL: la chiave contiene una revisione immutabile.
  `sync` la popola e la legge; `add` e `update` la popolano

La cache di contenuto e' indicizzata su `resolved` (uno sha), mai su `ref`: nessuna voce puo'
diventare stale. Le scritture sono su directory temporanea + rename, quindi un fetch interrotto non
lascia una voce parziale. E' un'ottimizzazione pura: cancellarla e' sempre sicuro, e con
`--no-cache` ogni comando si comporta come se non esistesse.

`sync` non usa la rete quando l'albero e' allineato al lock. La usa per ripristinare una risorsa
mancante o con digest divergente **che la cache di contenuto non copre**: un worktree nuovo, o un
`sync --restore` dopo che la risorsa e' gia' passata da questa macchina, restano quindi offline.
Quando la rete serve davvero e non c'e', quel `sync` e' exit 3, con il nome delle risorse che non ha
potuto ripristinare.

### Integrazione per sola materializzazione

`souk` scrive i propri file (`souk.yaml`, `souk.lock`), le destinazioni managed e la zona dei bundle
sotto `.souk/`. **Tre file dell'utente contengono una regione riscritta da `souk`**: il
`Taskfile.yaml` del progetto, che riceve un blocco di tre righe fra `# souk:begin` e `# souk:end`
(sezione 4), `.gitignore`, che riceve fra gli stessi marker i path delle risorse non committate, e
`.git/info/exclude`, che riceve quelli di un harness `custom` (sezione 2). Sono le uniche eccezioni,
insieme alle righe che `doctor --fix` aggiunge a `.gitattributes` (sezione 8).

Le rules sono un meccanismo nativo dell'agente, che carica da solo `.claude/rules/*.md`: `souk` si
limita a materializzarle nella directory, quindi non esiste nessun file di integrazione da tenere in
sincrono con il descrittore.

Lo stesso vale per i plugin: Claude Code carica come plugin, all'avvio della sessione, ogni
directory sotto `.claude/skills/` che porta un `plugin.json`, senza install e senza marketplace
(ADR-0012). Hook e server MCP arrivano in un progetto **solo dentro un plugin**: `souk` non scrive
in `.claude/settings.json` ne' in `.mcp.json`, che sono file del progetto, e Claude Code unisce gli
hook di un plugin a quelli del progetto.

Un clone o un worktree nuovo ha descrittore, lock e bundle; skill, plugin e rule arrivano col primo
`souk sync`, oppure sono gia' nel clone se dichiarati `commit: true`.

Questo vincola il meccanismo alle rules che vivono in una directory. Un harness che legge le
istruzioni da un singolo file dell'utente (Codex e `AGENTS.md`) salta le rule (sezione 10).

---

## 3. Descrittore `souk.yaml`

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/sourcesense/souk/main/souk.schema.json
version: 1

resources_dir: resources       # opzionale, default resources: dove i bundle seminano
commit: false                  # opzionale, default false: risorse managed fuori da git
commit_harnesses: [claude]     # opzionale, default [claude]: per chi si scrivono le risorse committate

registries:
  default: github.com/sourcesense/claude-registry   # un alias come gli altri
  acme: github.com/acme/claude-registry
  edge:                                             # forma lunga: il canale dell'alias
    source: github.com/acme/claude-registry
    ref: develop
  vicino: ../acme-registry                          # registry per path: nessuna ref

skills:
  - source: default                                 # ogni entry nomina il suo registry
    include: [skills/golang-review]
  - source: acme
    ref: main
    include:
      - packages/db-migrations
      - packages/otel-tracing
  - source: github.com/mattpocock/skills            # URL pieno
    ref: v2.1.0
    include: ["*"]                                  # repo non convenzionale: tutto l'albero
    exclude: ["packages/experimental-*"]
  - source: acme
    include: [skills/golang-review]
    as: acme-golang-review                          # rename: solo con un include a path singolo

plugins:
  - source: acme
    include: [tools/quality]                        # la directory del plugin; "." per un plugin alla radice

rules:
  - source: default
    include: [rules/golang, rules/java]
  - source: acme
    include: [rules/sourcesense-deploy]

bundles:
  - name: projects                                  # sempre una mappa, con il suo source
    source: default
  - name: release
    source: acme
    ref: v1.4.0
    as: cut                                         # rinomina l'installato: include, zone e variabili
    excludes: [release:version]                     # task che il progetto tiene per se'

unmanaged:                     # risorse che scrive il progetto: souk non le tocca mai
  - skills/my-hack
  - plugins/house-hooks
  - rules/house-style
```

### Regole di risoluzione

- **`default` e' un alias come gli altri**: il binario non conosce alcun registry, e un descrittore
  puo' non dichiararlo. Ogni entry di skills, plugins, rules e bundles nomina il suo registry
- **short-form rifiutata**: una entry stringa nuda (`- golang-review`, o il `name` nudo di un
  plugin) non nomina alcun registry, ed e' exit 2 per `sync`, `add` e ogni comando che legge il
  descrittore, con un messaggio che mostra la long-form equivalente. `doctor` la riporta come
  errore e `doctor --fix` la riscrive come `source: default` piu' `include: [<path>]`, sull'alias su
  cui si risolveva: il path e' quello che il lock registra, altrimenti quello dove un registry per
  path tiene il nome, altrimenti quello della convenzione. Un bundle senza `source:` e' rifiutato
  allo stesso modo, e `doctor --fix` gli aggiunge `source: default` quando l'alias e' dichiarato
- **plugin, long-form**: `include` porta il path della directory del plugin nel registry, `.` per
  un plugin alla radice del registry. Le chiavi sono quelle di `skills:` meno `as` (sotto)
- **long-form**: `source` (alias di registry, URL git o path locale), `ref` (branch/tag/sha, default
  HEAD del remoto), `include`/`exclude`, `as` (rename, sotto)
- **`include`/`exclude` contengono sempre path relativi alla root del registry**, con glob
  (`skills/*`, `packages/experimental-*`). Su un registry che segue la convenzione un nome nudo
  (`golang-review`) **non e' ammesso**: exit 2 al sync, con il suggerimento di scrivere
  `skills/golang-review`. Su un repo senza convenzione un path senza `/`
  e' una directory di primo livello (`archify`, per `archify/SKILL.md`) ed e' valido: e' il path
  che la discovery propone. Un pattern senza `/`, in `include` come in `exclude`, confronta anche
  il nome della risorsa
- **`exclude` filtra il risultato di `include`**, non l'albero del registry: si valuta dopo, e puo'
  togliere anche un path che `include` elenca letteralmente. Un'entry il cui `include` non seleziona
  nulla e' exit 2, con il path o il glob rimasto senza match
- **Un path di rule non porta mai l'estensione `.md`** (`rules/golang`, non `rules/golang/gofmt.md`):
  una rule e' la directory, non un file dentro di essa. `include`/`exclude` contengono path
  letterali
- **Registry per path**: `source` puo' essere un path (`../acme-registry`) con la stessa convenzione
  di cartelle di un registry git. Serve a un registry sviluppato accanto al progetto o condiviso dai
  pacchetti di un monorepo: e' un source, non una destinazione, quindi `sync` non lo scrive mai. Non
  ha ref e non ha `resolved`, quindi non e' il posto dove tenere **versionata** una risorsa - quello
  e' un registry git - e non e' il posto dove tenere le risorse del progetto, che si dichiarano
  `unmanaged`
- **`unmanaged`**: elenco di risorse che scrive il progetto e che nessun registry pubblica, nella
  forma `skills/<name>`, `plugins/<name>` o `rules/<name>`, una per riga e **mai un glob**. Non hanno source, non
  hanno entry di lock e non hanno digest: la riga dice soltanto che quella destinazione e' del
  progetto, quindi `sync` non la scrive, `sync --prune` non la cancella, `doctor` non la chiama
  orfana e `status` la mostra con stato `unmanaged`. Un bundle non puo' essere unmanaged: la sua
  zona sotto `.souk/` e' generata e quella seminata e' gia' del progetto. Dichiarare la stessa
  risorsa in `unmanaged` e in `skills`/`plugins`/`rules` e' exit 2: le due affermazioni si contraddicono sulla
  stessa directory. Il glob e' rifiutato perche' la lista e' esattamente cio' che `--prune`
  risparmia, e un pattern farebbe dipendere la sopravvivenza da un match invece che da una riga
  scritta da qualcuno
- **`commit`**: booleano, default `false`. `commit: true` in cima al descrittore committa ogni
  risorsa managed; `commit:` su una entry long-form di `skills`, `plugins` o `rules` vale per le
  risorse che quella entry seleziona e vince sul valore in cima, nei due sensi. `sync` scrive i path
  delle risorse non committate nel blocco di `.gitignore` (sezione 2). Un bundle e' sempre
  committato e non ha `commit:`
- **`commit_harnesses`**: lista degli harness per cui si scrivono le risorse committate, default
  `[claude]`; solo nomi della tabella, `custom` e' exit 2. Una risorsa `commit: true` si scrive, su
  ogni macchina, nelle directory che coprono `commit_harnesses` con la regola della sezione 2,
  qualunque siano gli harness della macchina; le copie per gli altri harness della macchina seguono
  la regola normale e sono ignorate da git
- **Il versioning e' sempre una ref git**: branch, tag o sha. Nessun semver, nessun range, nessuna
  risoluzione di dipendenze. `ref` identifica il repo per intero, non la singola risorsa. Un source
  per path non ha ref
- **Le destinazioni non stanno nel descrittore**: appartengono agli harness della macchina (sezione
  2). Un path non standard e' un harness `custom` in `.souk/local.yaml`
- **`resources_dir`**: dove i bundle seminano, default `resources`. Path relativo alla root del
  progetto; un path assoluto o che esce dalla root e' exit 2, come per un source per path. **Non e'
  una destinazione managed**: nessuna entry di lock registra un file seminato,
  quindi cambiarla non e' un move. Il `sync` successivo semina i file mancanti nella nuova
  directory e lascia la vecchia esattamente dov'e': quei file sono del progetto, e `souk` non
  cancella cio' che non possiede
- Collisione di nome tra due source: **errore** (exit 2), risolvibile con `as`: vedi sotto
- Il descrittore ha uno **JSON Schema** pubblicato (`souk.schema.json` nella root del repo di
  `souk`, servito via raw). `init` scrive come prima riga del file il commento
  `# yaml-language-server: $schema=<url>`, che da' completamento e validazione negli editor. E'
  documentazione, non un meccanismo: `souk` valida il descrittore per conto suo e non legge mai
  quella riga

### Canonicalizzazione dei source

Tre confronti fra source sono definiti sulla **forma canonica**, mai sulla stringa scritta
dall'utente: l'identita' di una entry di `sources` nel lock (`(url, ref)`, sezione 6), la collisione
di `presets apply` sulla entry letterale `(source, ref, path, as)` (sezione 5) e "due alias con la stessa
URL sono legali e no-op" (sezione 7). Senza forma canonica
`git@github.com:acme/repo.git` e `https://github.com/acme/repo` sarebbero due source diversi, con
due cloni e due entry di lock per lo stesso repo.

Un **source git** si canonicalizza cosi':

- scheme e credenziali cadono: `https://`, `ssh://`, `git@`, `user:token@`
- la forma scp-like `git@host:org/repo` diventa `host/org/repo`
- l'host va in **lowercase**; una porta non default resta (`host:2222/org/repo`)
- cadono un `.git` finale e ogni `/` finale
- il resto del path resta **case-sensitive** e non viene toccato

Risultato: `host[:port]/path/senza/.git`. E' la forma scritta in `sources[].url`. Le credenziali non
compaiono mai nel lock, che e' committato.

Un **source per path** si canonicalizza come path **relativo alla root del progetto**, ripulito e
con separatore `/`. Un path assoluto e' exit 2: renderebbe il descrittore non portabile.

### Collisione di nome e `as`

`include` contiene solo path, e il nome di destinazione di una risorsa e' per default l'ultimo
componente del suo path nel registry.

Due risorse dello stesso tipo che risolvono al medesimo nome sono **exit 2**, con entrambi i source
e i path nel messaggio. Il confronto e' **case-insensitive**: `golang-review` e `Golang-Review` sono
una collisione, perche' su macOS e Windows le due destinazioni sono lo stesso file. Skill e plugin
condividono `.claude/skills/`, quindi per la collisione sono **un solo tipo**: una skill e un plugin con
lo stesso nome sono exit 2 in `add` e in `sync`, mai una sovrascrittura.

Il rimedio e' `as`, che nomina esplicitamente la destinazione:

```yaml
skills:
  - source: default                  # dal registry default
    include: [skills/golang-review]
  - source: acme
    include: [skills/golang-review]
    as: acme-golang-review           # -> .claude/skills/acme-golang-review/
```

Regole:

- **`as` e' ammesso solo su una entry il cui `include` seleziona esattamente un path**. Con piu' di
  un path o con un glob e' exit 2: un nome solo per n risorse non ha significato, e non esiste una
  forma di rename per pattern
- Il nome scritto in `as` deve rispettare le stesse regole di un nome di risorsa e partecipa alla
  regola di collisione come qualunque altro nome, con lo stesso confronto case-insensitive
- Per una **rule**, `as` e' il nome della directory di destinazione: `as: golang-acme` materializza
  `.claude/rules/golang-acme/`
- Su un **plugin** `as` e' exit 2: la directory e' il prefisso che Claude Code da' alle skill del
  plugin, e deve essere il `name` del `plugin.json`. Una collisione fra plugin si risolve togliendo
  una delle due entry
- Nel **lock** la entry porta il nome finale in `name` e il path originale in `path` (sezione 6):
  il rename non lascia altra traccia, e il `digest` non cambia per effetto di `as` **tranne** nel
  caso della riscrittura del frontmatter di una skill, sotto

Per una skill, il frontmatter `name` di `SKILL.md` deve coincidere con il nome della directory
(sezione 8). Quando `as` li fa divergere, la materializzazione **riscrive quella singola riga** del
frontmatter al valore di `as`, lasciando tutto il resto del file byte per byte. Il `digest` e'
definito sull'albero materializzato (sezione 6), quindi resta coerente, ed e' l'unico caso in cui
due entry che puntano allo stesso path upstream hanno digest diversi. Per una rule non c'e' niente
da riscrivere: il suo nome e' il nome del file.

`as` non e' un canale di adattamento: la risorsa rinominata resta **managed**, quindi sovrascritta a
ogni `sync` come tutte le altre. Chi ha bisogno di modificarne il contenuto lo fa nel registry da
cui viene; chi vuole tenersi la modifica nel progetto toglie la entry e dichiara la destinazione
`unmanaged`, prendendosela in carico.

`presets` **non e' una chiave di `souk.yaml`**: un preset viene espanso nelle sezioni sopra e non
lascia altra traccia nel descrittore che un commento di provenienza per ogni entry scritta
(sezione 5).

---

## 4. Convenzione del registry

Nessun file di indice: la struttura e i file marcatori sono il contratto. Il registry e' un repo
git (o una directory) con questa struttura:

```
registry/
  plugins/
    polaris-quality/           # plugin: directory con .claude-plugin/plugin.json, a ogni profondita'
      .claude-plugin/
        plugin.json            # obbligatorio: name, description
      hooks/hooks.json
      scripts/gate.sh
      skills/gate/SKILL.md     # le skill che il plugin carica
  skills/
    golang-review/
      SKILL.md                 # obbligatorio, con frontmatter name+description
      references/...
    backend/                   # categoria: non e' una skill, non ha SKILL.md
      db-migrations/
        SKILL.md
  rules/
    golang/                    # sempre una directory, installata intera
      README.md                # opzionale: la description, non installata
      gofmt.md
      testing.md
    java/
      style.md
  bundles/
    projects/
      Taskfile.yaml            # obbligatorio: e' cio' che rende la directory un bundle
      README.md                # la sua description, e l'unico file non installato
      scripts/
        check.sh               # bit di esecuzione preservato
      resources/
        projects.json          # seminato nel progetto, poi del progetto
  presets/
    go-service.yaml            # solo forma piatta: un preset non porta file
```

- Il **nome** della risorsa e' il nome della directory (skills, rules, bundles), il `name` del
  `plugin.json` (plugins) o il nome del file `.yaml` (presets)
- Una **rule e' sempre una directory**, installata intera: i singoli `.md` che contiene non hanno
  nome nella convenzione, sono il suo contenuto. Il `README.md` alla sua radice ne porta la
  `description` per le listing e **non** viene materializzato: Claude Code carica
  incondizionatamente ogni `.md` privo di `paths:`, quindi installarlo lo trasformerebbe in
  un'istruzione sempre attiva
- Il frontmatter di una rule e' **opzionale** e ha due chiavi con due proprietari distinti:
  - `paths`: lista di glob, **chiave nativa di Claude Code**, che con essa carica la rule solo
    quando lavora su file corrispondenti; senza `paths` la rule viene caricata a ogni sessione.
    `souk` la **preserva verbatim** in materializzazione e non la interpreta
  - `description`: non ha piu' un ruolo nel file di una rule. La description della rule vive nel
    `README.md` alla radice della directory, che e' l'unico file non materializzato

  I file di una rule sono copiati **verbatim**: `souk` non riscrive nulla dentro una rule

  Il `digest` e' definito sull'albero materializzato, quindi resta coerente in entrambi i casi
- La `description` di un bundle e' quella del frontmatter del suo `README.md`, la stessa regola
  delle rule, e come per le rule quel file non viene installato
- La discovery di `rules/`, `bundles/` e `presets/` e' uno scan a **profondita' 1**. Quella di
  `skills/` no: una skill e' marcata dal proprio `SKILL.md` e un registry e' libero di archiviarla
  sotto directory di categoria, quindi `skills/` viene **percorso** (stesso walk dei repo non
  convenzionali: `.git/` e dotdir esclusi, tetto di profondita' 5, e la sottodirectory di una skill
  e' suo contenuto, non si scende)
- Un **plugin** e' marcato dal proprio `.claude-plugin/plugin.json`, ovunque stia nel registry,
  radice del registry compresa: la sua discovery e' lo stesso walk, su qualunque repo, convenzionale
  o no. Il `plugin.json` e' l'unico marcatore, ed e' il file che Claude Code cerca
- La `.claude/` di un registry non e' mai contenuto del registry: cio' che un registry installa o
  tiene per se' non compare in `ls -a`, nel picker di `add` ne' in `--all`, convenzionale o no,
  anche quando un `plugin.json` nomina un path al suo interno

### Plugin

Un **plugin** e' una risorsa (ADR-0012): si dichiara sotto `plugins:`, si materializza in
`.claude/skills/<name>/` con `<name>` = il `name` del suo `plugin.json` quando `claude` e' fra gli
harness della macchina, ha una entry di lock e un `digest`, ed e' managed come una skill. Claude
Code lo carica da li' con tutto cio' che porta. Ogni altro harness lo salta.

**Cosa si materializza** e' il plugin come lo legge Claude Code, con i path relativi del source:

- `.claude-plugin/` intera
- le directory di componente di default, intere quando ci sono: `commands/`, `agents/`, `hooks/`,
  `output-styles/`, `workflows/`, `themes/`, `monitors/`, `bin/`, piu' `scripts/` per convenzione
  documentata
- sotto `skills/`, solo le skill che il plugin carica (sotto)
- i file di default: `.mcp.json`, `.lsp.json`, `settings.json`, `package.json` e il suo lockfile
- ogni path, file o directory, che una chiave qualunque del `plugin.json` nomina con un `./`
  iniziale, a ogni livello di annidamento, purche' resti dentro il plugin

Tutto il resto - README, documentazione, le skill che il plugin non carica, `rules/`, `presets/`,
altri plugin annidati - resta nel registry: un plugin alla radice del registry (`mattpocock/skills`)
installa il plugin, non il repo. Il bit di esecuzione e' preservato e un symlink e' rifiutato, come
per ogni altra risorsa. Uno script che un hook chiama da fuori di questo insieme non viene
installato: `doctor` lo segnala (sezione 8).

**Le skill che un plugin carica** sono l'**unione** di:

- le skill figlie dirette di `<plugin>/skills/` (`<plugin>/skills/<nome>/SKILL.md`)
- le `skills` del `plugin.json`: un path o un array di path, relativi al plugin. Un path che
  contiene `SKILL.md` e' quella skill, altrimenti sono le skill sue figlie dirette. La chiave si
  **aggiunge** alla directory di default

Sono skill come le altre. Una si prende da sola con `souk skills add`: si installa in piano, senza
gli hook del plugin. Avere installati sia il plugin sia una delle sue skill e' un warning di
`doctor`, perche' Claude Code carica quella skill due volte.

**Raggruppamento delle skill**. La listing e il picker delle skill raggruppano le skill di un
registry sotto il plugin che le carica, letto da ogni `plugin.json`:

- `souk skills add <plugin>` **espande** il plugin nelle sue skill, una entry per skill: il
  descrittore porta i path delle skill e non il plugin, e nessun hook arriva con loro. Il plugin
  intero e' `souk plugins add`
- `skills ls -a` mostra la colonna `PLUGIN` **solo** dove un plugin carica una skill. Le skill che
  nessun plugin carica stanno sotto `altre`, che e' un'intestazione e **non** e' selezionabile:
  `souk skills add altre` non esiste
- Una skill che piu' plugin caricano e' elencata sotto il **primo** in ordine di nome
- L'ordine di **ogni** listing `-a` e' `(registry, plugin, nome)`. Il registry viene prima perche'
  un plugin appartiene al registry che lo pubblica: mescolare i plugin di due registry
  raggrupperebbe cio' che non e' un gruppo, e per i tipi senza plugin l'ordine degenera in
  `(registry, nome)`. Dentro un registry i plugin vengono in ordine di nome e `altre` sta sempre in
  fondo
- Nomi di plugin e nomi di skill vivono in **un solo spazio** sotto `souk skills add`: `X` che e'
  entrambe le cose e' **exit 2** con l'invito a qualificare. Una precedenza silenziosa installerebbe
  qualcosa di diverso da cio' che e' stato scritto

Le rule restano un tipo a se': Claude Code non carica rule da un plugin.

### Struttura

- Un registry puo' esporre solo alcune delle quattro directory
- Sub-registry: `include` puo' puntare a un path che non e' sotto `skills|rules|bundles`
  (es. `packages/x`); il tipo viene inferito dalla sezione di `souk.yaml` in cui appare e il path
  e' usato tale e quale. Questo rende compatibili repo terzi che non seguono la convenzione

### Le due zone di un bundle

Un bundle e' **un `Taskfile.yaml`**, piu' gli script che chiama e le risorse che semina. Due zone,
distinte dalla **posizione**, con un regime fisso ciascuna:

| Nel bundle | Nel progetto | Regime |
|---|---|---|
| `Taskfile.yaml` | `.souk/bundles/includes/Taskfile.<name>.yaml` | **managed**: riscritto a ogni sync |
| `scripts/` | `.souk/bundles/scripts/<name>/` | **managed**: riscritto a ogni sync |
| `resources/` | `<resources_dir>/<name>/` | **seminato**: scritto solo se il file manca, poi del progetto |
| `README.md` | da nessuna parte | e' la sua description |

Non esiste un terzo regime e non esiste un override per-entry: **dove sta un file decide cosa gli
succede**. `.souk/` porta la stessa regola di `.claude/` - non si edita, il sync successivo lo
riscrive - e tutto cio' che sta fuori appartiene al progetto.

**Niente viene renderizzato.** I file sono copiati byte per byte; cio' che deve variare e' una
variabile di Task, risolta al momento dell'esecuzione dal file che la usa. Un file che contiene
`{{ }}` per conto suo - un chart Helm, un workflow GitHub Actions - attraversa intatto, un file puo'
essere omesso dal bundle senza lasciare traccia, e due bundle convivono sullo stesso progetto
perche' ognuno scrive sotto il proprio nome.

Il `digest` di un bundle copre **solo la zona managed**. Conseguenza per costruzione, non per
convenzione: `sync --check` non puo' chiamare drift una risorsa seminata che il progetto ha
modificato. Nessun comando successivo puo' sbagliarsi su questo punto.

Un file seminato viene scritto **quando manca**, e da li' in poi e' del progetto. Tre conseguenze,
tutte e tre volute: un file aggiunto upstream arriva al sync successivo; un file che il progetto ha
cancellato torna; un file rinominato upstream arriva **accanto** al vecchio, che resta. Sono il
prezzo di tenere `souk` fuori dai file che il progetto possiede: nessun lock li registra, quindi
nessun comando riporta su di essi.

### Cosa `souk` genera per i bundle

Due file, oltre alle copie.

**`.souk/bundles/Taskfile.yaml`** - l'aggregatore, interamente di `souk`, riscritto dal descrittore
a ogni sync. Un include per ogni bundle dichiarato:

```yaml
version: '3'

# Generated by souk. Do not edit: rewritten at every sync.
includes:
  projects:
    taskfile: ./includes/Taskfile.projects.yaml
    dir: "./"
    flatten: true
    vars:
      SCRIPTS_DIR:
        sh: realpath "{{.ROOT_DIR}}/.souk/bundles/scripts/projects"
      RESOURCES_DIR:
        sh: realpath "{{.ROOT_DIR}}/resources/projects"
      PROJECT_ROOT:
        sh: realpath "{{.ROOT_DIR}}"
```

**Il `Taskfile.yaml` del progetto** - l'unico file che `souk` **modifica** senza possederlo. Riceve
un blocco marcato, e nient'altro:

```yaml
includes:
  # souk:begin - generated by souk, do not edit
  souk:
    taskfile: ./.souk/bundles/Taskfile.yaml
    flatten: true
  # souk:end
```

- Se il blocco c'e', `souk` lo riscrive; se non c'e', lo appende a `includes:`; se `includes:` non
  c'e', lo crea
- Se `Taskfile.yaml` non esiste, `souk` lo crea con `version: '3'` e il blocco: un progetto che
  aggiunge un bundle vuole i task
- Se qualcuno cancella il blocco, torna al sync successivo. `souk` non puo' distinguere "cancellato
  apposta" da "mai scritto"
- Quando l'ultimo bundle esce dal descrittore, il blocco sparisce e `.souk/bundles/` viene rimossa

Il blocco e' di tre righe e non cambia mai, qualunque cosa succeda ai bundle: tutta la generazione
che cambia sta un livello piu' sotto, dentro `.souk/`. La scrittura passa per l'albero di parse
dello YAML, lo stesso meccanismo con cui `souk` scrive `souk.yaml` (sezione 5), quindi tutto cio'
che sta fuori dai marcatori sopravvive byte per byte.

### Il contratto delle variabili

Ogni taskfile di bundle e' scritto contro tre variabili, tutte assolute, tutte passate dall'include
generato:

| Variabile | Valore |
|---|---|
| `SCRIPTS_DIR` | `.souk/bundles/scripts/<name>` |
| `RESOURCES_DIR` | `<resources_dir>/<name>` |
| `PROJECT_ROOT` | La root del repository che ospita il bundle |

Un bundle non assume mai dove e' stato installato e non raggiunge mai i propri file con un path
relativo. `PROJECT_ROOT` non e' ridondante rispetto a `ROOT_DIR` di Task: `ROOT_DIR` e' la directory
del taskfile **root**, su cui un bundle incluso da altrove non puo' contare.

`resources/<name>` fa si' che due bundle non collidano mai su un nome di file, esattamente come
`.claude/skills/<name>/` gia' fa.

Su Task 3.53.1, verificato:

- **`flatten: true` non annida i namespace**, a nessuna profondita': `task -l` elenca
  `projects:check`, non `souk:projects:check`. Conseguenza per chi scrive un bundle: il nome lungo
  va scritto per esteso dentro il taskfile del bundle, perche' l'include non mette prefissi
- **Due definizioni dello stesso nome di task sono un errore, non un override**: Task rifiuta di
  eseguire *qualunque* task, non solo quello in collisione. Vale fra progetto e bundle e fra due
  bundle
- **`excludes:` e' il meccanismo di override**, e attraversa l'annidamento: il task elencato sparisce
  dall'include, la definizione del progetto resta sola, e le chiamate da dentro il bundle risolvono
  a quella del progetto. Un `excludes:` che nomina un task inesistente e' silenziosamente inefficace

Quindi un override si dichiara in `souk.yaml` (`excludes:`) e `souk` lo scrive nell'aggregatore, mai
nel blocco dentro il file del progetto.

`souk` **non esegue mai codice**: copia file e basta, non c'e' hook di post-install, quindi
installare un bundle equivale a un `git clone`. Gli script che un bundle porta li
esegue **Task**, quando qualcuno lancia il task che li chiama: e' codice di terze parti che entra
nel repo come qualunque dipendenza, si legge in diff e si revisiona in code review (sezione 9).

---

## 5. Presets

Un **preset** e' un `souk.yaml` parziale pubblicato in un registry: la forma con cui si formalizza
un setup ricorrente (le skill, i plugin, le rule e i bundle che un certo tipo di progetto usa sempre) e lo si
rende applicabile con un comando.

Porta **dichiarazioni, non file**. Non e' ne' managed ne' del progetto: e' un macro espanso una volta sola
dentro `souk.yaml`, dopo la quale non esiste piu'.

### Schema

`presets/<name>.yaml`, sette chiavi ammesse - `version`, `description`, `registries`, `skills`,
`plugins`, `rules`, `bundles` - con **grammatica identica a quella di `souk.yaml`** (sezione 3):
long-form, `ref`, `include`/`exclude`, `as`, `excludes`.

`resources_dir`, `commit` e `commit_harnesses` non sono fra le sette: cosa un progetto committa, e
dove un bundle semina cio' che il progetto poi possiede, e' una scelta del progetto e non di un
preset. `unmanaged` non e' fra le sette per la stessa ragione, piu' una:
sono risorse che quel progetto scrive, e un registry non puo' saperne niente. Una chiave fuori
dalle sette e' exit 2 come qualunque altra chiave ignota.

```yaml
version: 1
description: Servizio Go con deploy Sourcesense

registries:
  sourcesense: github.com/sourcesense/claude-registry
  acme: github.com/acme/claude-registry

skills:
  - source: sourcesense
    include: [skills/golang-review]
  - source: acme
    ref: v1.4.0
    include: [packages/otel-tracing]

rules:
  - source: sourcesense
    include: [rules/golang]

bundles:
  - name: release
    source: sourcesense
    excludes: [release:version]
```

Qualunque altra chiave e' errore di configurazione (exit 2) al momento dell'`apply`. `registries`
serve alla **chiusura referenziale**: un preset che referenzia l'alias `acme` deve dichiararlo,
altrimenti e' inapplicabile in un progetto che non lo ha.

Un preset puo' dichiarare l'alias `default` come qualunque altro, e come ogni altro deve dichiararlo
per nominarlo. Le short-form sono rifiutate come nel descrittore.

`include`/`exclude` di un preset vengono scritti nel descrittore **verbatim**: nessuna espansione
dei glob al momento dell'`apply`.

La collisione in fase di `apply` e' definita sulla **entry letterale** `(source, ref, path, as)`, non
sul nome della risorsa: senza espandere i glob i nomi prodotti non sono noti. Conseguenza: un preset
che porta `skills/golang-review` in un descrittore che ha gia' `skills/*` dallo stesso source non
collide qui, e il doppione emerge come collisione di nome al `sync` successivo (sezione 3), con quel
messaggio.

### Preset per posizione

`presets apply` e `init --preset` accettano, oltre al nome, la posizione di un file di preset che
non sta in un registry:

- `<git-url>//<path>@<ref>`: il file `<path>` del repository a `<ref>` (HEAD senza `@<ref>`), letto
  con lo stesso clone autenticato dei registry;
- un URL `https://` di un file `.yaml` raw.

Le regole sul contenuto sono le stesse di un preset per nome. Provenienza:
`# from preset <git-url>//<path>@<sha risolto>` per git, `# from preset <url>` per https. Una
posizione irraggiungibile e' exit 3, un path o un file assente exit 2; in entrambi i casi
`souk.yaml` resta com'era.

### Semantica di `apply`

`souk presets apply <name>...` espande il preset in `souk.yaml`, poi esegue `sync` (`--no-sync`
per evitarlo).

Merge in un descrittore esistente:

| Caso | Comportamento |
|---|---|
| entry identica per `(source, ref, path, as)` a una gia' presente | **skip + warning**: vince la entry esistente |
| alias registry stesso nome, URL diverso | **errore** exit 2 |
| alias registry identico | no-op silenzioso |

`apply` e' **solo additivo**. Non esiste `overwrite`, non esiste `--force`: se una ref cambia
upstream nel preset, riallinearla e' lavoro manuale. `souk` non sovrascrive una scelta che l'utente
ha nel proprio descrittore.

Conseguenza: **l'applicazione multipla non e' commutativa**. `apply base osservabilita` con una
entry in collisione fa vincere `base`, con un warning per ogni collisione. Non e' un errore: preset
che si sovrappongono parzialmente sono un caso d'uso previsto.

### Riallineamento upstream

Non esiste `presets diff`. Il meccanismo e' `souk presets apply <name> --dry-run`: essendo `apply`
additivo con skip+warning, il dry-run **e'** il diff (mostra cosa aggiungerebbe e su cosa
collide). Un `apply` successivo raccoglie le sole aggiunte upstream.

### Provenienza

Ogni entry effettivamente scritta porta un commento:

```yaml
skills:
  # from preset go-service@3f9a1c
  - source: sourcesense
    include: [skills/golang-review]
```

Per-entry e non in un blocco unico in testa al file: la merge policy mescola le entry del preset con
quelle dell'utente, quindi un elenco in testa mentirebbe dopo il primo `add` manuale.

Dopo una ri-applicazione, entry diverse portano sha diversi (`@3f9a1c` accanto a `@7b2d40`): ogni
riga dice quando e' entrata. La domanda "quali progetti sono ancora sul preset vecchio" si risponde
con un grep su questi commenti: e' l'**unica** traccia di un preset, che nel lockfile non compare
(sezione 6).

La scrittura di `souk.yaml` richiede quindi un writer YAML **comment-aware** (manipolazione
dell'albero, non `marshal` di struct), usato da `apply` come da `add` e `rm`.

### Cosa un preset non fa

- **Nessun nesting**: un preset non ne referenzia altri
- **Nessun riferimento vivo**: non essendo `presets` una chiave di `souk.yaml`, un aggiornamento
  upstream non raggiunge automaticamente i progetti. Si scopre con `apply --dry-run`, si raccoglie
  con un nuovo `apply`
- **Nessuna traccia nel lockfile**: `sync` non sa nemmeno che i preset esistono
- **Solo registry convenzionali**: nessun `--include` verso repo terzi

---

## 6. Lockfile `souk.lock`

Generato, committato, mai editato a mano.

```yaml
version: 1
generated_by: souk 0.1.0

sources:
  - url: github.com/sourcesense/claude-registry
    ref: main
    resolved: 3f9a1c2b8e...        # commit sha, l'unica cosa che rende sync deterministico
  - dir: ../acme-registry          # source per path: nessuna ref, nessun resolved

skills:
  - name: golang-review
    source: github.com/sourcesense/claude-registry
    resolved: 3f9a1c2b8e...
    path: skills/golang-review
    digest: sha256:aa11...          # hash dell'albero materializzato
  - name: db-migrations
    source: ../acme-registry
    path: skills/db-migrations
    digest: sha256:cc33...          # per un source per path il digest e' l'unico pin

plugins:
  - name: polaris-quality           # il name del plugin.json
    source: github.com/sourcesense/claude-registry
    resolved: 3f9a1c2b8e...
    path: plugins/polaris-quality
    digest: sha256:ee55...          # l'insieme materializzato, non la directory del registry

rules:
  - name: golang
    source: github.com/sourcesense/claude-registry
    resolved: 3f9a1c2b8e...
    path: rules/golang
    digest: sha256:bb22...

bundles:
  - name: projects
    source: github.com/sourcesense/claude-registry
    resolved: 3f9a1c2b8e...
    path: bundles/projects
    digest: sha256:dd44...          # solo la zona managed: mai i file seminati
```

`name` e' il **nome di destinazione**: l'ultimo componente di `path`, oppure il valore di `as`
quando la entry del descrittore lo dichiara (sezione 3). Per un plugin e' il `name` del suo
`plugin.json`, e il `path` e' la directory del plugin nel registry (`.` alla radice). Il rename non ha una chiave propria nel
lock - `name` e `path` che divergono lo dicono gia' - ma cambia il `digest` di una skill, perche' la
riga `name` del frontmatter viene riscritta in materializzazione.

`path` ha un solo significato in tutto il file: **path della risorsa dentro il registry**. La
posizione di un registry per path sta in `sources` sotto la chiave `dir:`, mai sotto `path:`.

Il lock non ha una sezione `unmanaged` e non ha `resources_dir`: le risorse unmanaged non hanno
source ne' digest, e nessun file seminato e' registrato da nessuna parte. Cio' che il lock ignora e'
esattamente cio' su cui `souk` non riportera' mai.

Il lock non registra destinazioni: e' identico su ogni macchina, qualunque siano i suoi harness, e
resta funzione pura del descrittore. Il digest copre l'albero della risorsa, non la sua
destinazione.

`ref: main` + `resolved: <sha>`: `sync` usa sempre `resolved`. Solo `souk update` ri-risolve
`ref` e riscrive il lock. Una entry di `sources` e' identificata da `(url, ref)`: lo stesso repo su
due ref sono due entry, e `resolved` non e' mai ambiguo.

Un source per path ha `dir:` invece di `url:` e non ha `resolved`: e' committato nel progetto,
quindi versionato con esso. Il `digest` resta, ed e' cio' che permette a `doctor` di distinguere
"risorsa locale modificata" da "risorsa ricopiata a mano in `.claude/`".

### Definizione del `digest`

Il `digest` e' l'unico dato del lock che `sync` confronta con il filesystem (passo 4) e su cui
`doctor` fonda il warning "alterata a mano". Deve quindi essere **identico su ogni macchina e ogni
OS** a parita' di contenuto, e non puo' dipendere dall'ordine di visita del filesystem.

E' `sha256` sulla **serializzazione canonica dell'albero materializzato**: cio' che finisce nella
destinazione managed, dopo la rimozione di `description` dal frontmatter di una rule (sezione 4) e
la riscrittura di `name` nel frontmatter di una skill rinominata con `as` (sezione 3), non l'albero
come sta nel registry.

1. Si raccolgono i **file regolari** dell'albero. Le directory non compaiono: una directory vuota
   non e' rappresentabile e nemmeno materializzabile. Symlink e path assoluti sono gia' error di
   `doctor` (sezione 8) e non entrano nel calcolo
2. Il path di ogni file e' **relativo alla root della risorsa**, con separatore `/`
3. I file sono ordinati per **byte order del path**, mai per un ordine locale-dipendente
4. Il `mode` e' `100755` se il bit di esecuzione utente e' attivo, `100644` altrimenti. Nient'altro
   entra: mtime, uid/gid e permessi di gruppo sono ignorati
5. Per ogni file si accumula, in quest'ordine:
   `<mode> <path>\n` + `<lunghezza del contenuto in decimale>\n` + `<contenuto byte per byte>`.
   La lunghezza esplicita rende la serializzazione non ambigua: nessun contenuto puo' fingersi
   l'header del file successivo
6. `digest = "sha256:" + hex(sha256(serializzazione))`

Il contenuto entra **byte per byte**: nessuna normalizzazione dei newline, nessuna normalizzazione
Unicode dei path. Conseguenza operativa: un checkout che riscrive i file (git con
`core.autocrlf=true` su Windows) fa divergere il digest di tutto l'albero managed, e `sync` lo
ri-scarica ogni volta. La convenzione e' quindi che un progetto `souk` committi un `.gitattributes`
con `.claude/** -text`; `doctor` lo segnala quando manca (sezione 8).

Il `mode` del passo 4 ha lo stesso problema per un'altra via: con `core.filemode=false` - default su
Windows, e non raro su volumi montati - git non ripristina il bit di esecuzione, quindi ogni file
eseguibile di una risorsa managed si presenta come `100644` e fa divergere il digest dell'intera
risorsa a ogni checkout. Il rimedio e' la stessa cosa che git usa per se': committare il bit
(`git update-index --chmod=+x`) e non disattivare `filemode` sul repo. `doctor` segnala la
configurazione insieme al check su `.gitattributes` (sezione 8), e lo fa **solo** se almeno una
risorsa managed contiene un file eseguibile: senza, la config e' irrilevante.

La definizione e' la stessa per un source git e per uno per path: il digest e' funzione del solo
albero materializzato, mai del source.

### Bundle nel lock

Un bundle sta nel lock come una skill - nome, source, revisione risolta, digest - e il suo `digest`
copre **solo la parte managed**: `includes/Taskfile.<name>.yaml` e `scripts/<name>/`. Cio' che il
bundle semina sotto `<resources_dir>/<name>/` non entra in nessun digest e non ha nessuna entry,
quindi non esiste nessun modo per cui un file che il progetto ha modificato possa essere chiamato
drift.

Anche la entry di un bundle porta il suo `path`, perche' con un `include` verso un path non
convenzionale (sub-registry, sezione 4) il nome non basta a ritrovare l'albero upstream.

**Il lock e' funzione pura di descrittore + revisioni risolte, senza eccezioni**: nessun campo e'
il verbale di un evento passato, `sync` non riporta
niente dal lock precedente al lock nuovo (sezione 7, passo 2) e `doctor` confronta lock e
descrittore per intero.

Non esiste una sezione `presets`: il lock e' rigenerato a ogni `sync` da descrittore e revisioni,
mentre i preset non hanno controparte nel descrittore, quindi qualsiasi entry evaporerebbe al primo
`sync`. La provenienza vive nei commenti per-entry (sezione 5).

Quando l'ultima risorsa di un source viene rimossa, la sua entry in `sources` sparisce.
Un `version:` non riconosciuto (descrittore o lock) e' exit 2 con "update souk".

---

## 7. CLI

### Comandi centrali

```
souk init                        # crea souk.yaml e applica il preset di default
souk sync                        # riconcilia il filesystem con souk.yaml + souk.lock
souk sync --check                # nessuna scrittura; exit 1 se descrittore, lock e albero divergono (CI)
souk sync --frozen               # materializza esattamente il lock; exit 1 invece di riscriverlo (CI)
souk sync --dry-run              # stampa il piano di modifiche
souk sync --prune                # cancella anche le risorse managed orfane
souk sync --restore              # solo passi 1-4 e 6: ripristina il managed, non tocca altro
souk status                      # tabella: risorsa, tipo, origine, stato
souk doctor                      # validazione (sezione 8)
souk update [<name>...]          # ri-risolve le ref, riscrive il lock, poi sync
souk contribute [<name>...]      # branch per risorsa divergente sul registry d'origine, poi stampa l'URL della PR
souk contribute --yes            # senza conferma (obbligatorio senza terminale)
souk contribute --dry-run        # riepiloghi e branch, nessun push
souk contribute -m <title>       # sostituisce il titolo del commit
```

`contribute` prende le risorse **divergenti** (lo stesso confronto col `digest` del lock che usa
`doctor`) il cui source e' un registry nominato in `registries:`: un branch
`souk/<skills|plugins|rules|bundles>/<name>` per risorsa, con un solo commit, spinto con `git push`
(nessuna API, nessun fork). Il contributo e' il diff tra cio' che il lock (`resolved`) materializzerebbe e
l'albero del progetto, applicato alla testa della `ref` direttamente o con un merge a tre vie sui
blob originali; progetto, lock e descrittore non vengono mai scritti. Un diff che si applica parte
anche se la `ref` e' avanzata oltre `resolved`, con un warning che nomina le due revisioni; un
conflitto e' exit 4, una modifica che la testa ha gia' per intero e' exit 2, entrambi con l'invito
a un `update`. Un branch `souk/...` gia' presente sul registry e' exit 2: `souk` non sovrascrive un
branch che qualcuno puo' stare revisionando. La riga `name:` di una skill installata con `as` non e'
contribuibile. Un URL git dichiarato sulla entry, un path registry, le risorse `unmanaged` e i
file seminati di un bundle sono riportati come non contribuibili. Senza `--yes` e senza terminale e'
exit 2. Vedi ADR-0008, ADR-0009, ADR-0010.

`sync` e' l'unico writer di `.claude/`, di `.souk/bundles/`, del blocco marcato nel `Taskfile.yaml`
del progetto e dei file seminati; `souk.yaml` lo scrivono `add`/`rm`/`registry`/`presets apply`.

`init` scrive `souk.yaml` e applica un preset (ADR-0013), nell'ordine:

- `--preset <ref>` (ripetibile): nome, posizione `<git-url>//<path>@<ref>` o URL `https://`;
- `SOUK_DEFAULT_PRESET`, nelle stesse forme: vale per ogni `init` della macchina, ed e' cosi' che
  un'azienda punta le sue persone al proprio preset;
- il **preset di default**, il file raw
  `https://raw.githubusercontent.com/sourcesense/souk/<tag>/presets/default.yaml`, dove `<tag>` e'
  la versione del binario (`v2.0.0` per 2.0.0) e `main` per una build senza tag. Dichiara registry
  pubblici e nessuna risorsa; il suo commento di provenienza e' quello di ogni preset https.

`--no-preset` non applica niente e scrive `registries: {}`. Un preset che non si applica rimuove il
`souk.yaml` appena scritto.

`init` non adotta niente: in un progetto che gia' usa Claude Code, cio' che
sta sotto `.claude/` resta **orfano** (sezione "Orfani"). Chiude quindi stampando il conteggio di
quello che ha trovato in `.claude/skills/` e `.claude/rules/` e rimandando a `souk doctor`, che per
ogni risorsa ha gia' il fix (sezione 8). Nessuna adozione automatica: dichiararle `unmanaged` o
installarle da un registry e' una decisione di chi lavora sul progetto, non di `init`.

Ogni comando `add`/`rm` = mutazione di `souk.yaml` + `sync` implicito (`--no-sync` per evitarlo).

Semantica di `sync`:

1. Carica `souk.yaml` e, **prima di toccarlo**, `souk.lock` come sta sul disco (il *lock
   precedente*): e' l'unica memoria di cio' che `souk` tracciava fino a un istante prima
2. Calcola il lock nuovo dal descrittore, senza riportare niente dal precedente (sezione 6). Se
   coincide col precedente non lo riscrive; se una entry non ha `resolved` (entry nuova, lock
   assente) la risolve, e senza rete e' exit 3
3. **Insieme da cancellare** = risorse managed presenti nel lock **precedente** e assenti dal nuovo.
   Lock precedente assente = insieme vuoto: cio' che `souk` non ha mai tracciato non lo cancella
   (e' il mestiere di `--prune`)
4. **skills/plugins/rules**: per ogni entry del lock nuovo confronta il `digest` con l'albero sul
   filesystem. Uguale -> no-op. Divergente o mancante -> ri-scarica dal source e sovrascrive
5. **bundles**: riscrive la zona managed sotto `.souk/bundles/` con lo stesso confronto di digest
   del passo 4, semina i file di `resources/` che mancano nel progetto e non tocca quelli che ci
   sono, poi rigenera l'aggregatore e il blocco marcato nel `Taskfile.yaml` del progetto
6. Scrive il lock nuovo, per ultimo: un'interruzione lascia il lock precedente, che descrive ancora
   correttamente cio' che era tracciato

`--frozen` esegue tutti i passi ma **non risolve e non riscrive**: al passo 2, se il lock nuovo
calcolato dal descrittore differisce dal precedente per qualcosa - una entry in piu' o in meno, una
`ref` cambiata, un `resolved` mancante da risolvere - e' **exit 1** con la differenza, invece di
riscrivere il lock. Il passo 6 non scrive nulla. Tutto il resto e' un `sync` normale: le risorse
mancanti o con digest divergente vengono materializzate esattamente ai `resolved` che il lock
dichiara.

E' la modalita' della pipeline che deve **installare**, non solo verificare, e la differenza con
`--check` e' netta: `--check` risponde a "descrittore, lock e albero sono coerenti?" senza scrivere
niente; `--frozen` risponde a "materializza cio' che il lock dichiara, e fallisci se il lock non e'
gia' allineato al descrittore". Un checkout nuovo non ha le risorse non committate, quindi in CI
`--check` le riporta come mancanti: il gate e' `--frozen`, che le materializza e fallisce se il lock
non e' allineato, seguito da un `git status` pulito, che mostra ogni file committato che `--frozen`
ha dovuto riscrivere. `--check` da solo e' il gate su una working copy gia' syncata e per le risorse
`commit: true`. I due flag sono combinabili solo nel senso di lanciarli in
sequenza: insieme sulla stessa riga sono exit 2, perche' `--check` non scrive per definizione.

`--restore` ripristina le risorse managed mancanti o con digest divergente - la zona managed dei
bundle compresa - e **non semina niente**: e' la risposta al warning di `doctor` sul digest, non un
sync completo, quindi nessun file nuovo comparso upstream arriva sotto `<resources_dir>/`. Se non
c'e' niente da ripristinare stampa "Nothing to restore." ed e' exit 0. Se c'e', legge dalla cache di
contenuto quando la copre (sezione 2) e dal registry per path committato quando il source e' per
path: in entrambi i casi resta offline. Solo un source git non
ancora in cache richiede rete, ed e' exit 3 senza.

Idempotente. Interrompibile: scritture su file temporaneo + rename, **atomiche per file, non per
albero**. Un'interruzione lascia un sottoinsieme applicato che il `sync` successivo completa (safe,
perche' la semina non tocca i file esistenti). Nessun lock fra processi: due `sync` concorrenti dallo
stesso lock producono gli stessi byte, e il caso peggiore - uno materializza mentre l'altro fa
`--prune` - lascia uno stato misto che il `sync` successivo ripara.

### Orfani e `--prune`

Due situazioni diverse, che `sync` tratta in modo opposto:

| | Definizione | Cosa fa `sync` |
|---|---|---|
| **obsoleta** | presente nel lock **precedente** e assente dal lock nuovo, cioe' la sua riga e' stata tolta da `souk.yaml` | la **cancella**: e' il passo 3 |
| **orfana** | il lock non la conosce, ne' prima ne' dopo: copiata a mano, oppure rimasta dopo che qualcuno ha cancellato `souk.lock` | non la tocca: solo `--prune` la cancella |
| **unmanaged** | dichiarata in `unmanaged:` (sezione 3): il progetto ha detto che quella destinazione e' sua | non la tocca **mai**, `--prune` compreso |

Cancellare `souk.lock` a mano trasforma quindi ogni risorsa obsoleta in orfana: il lock e' l'unica
memoria di cio' che era tracciato.

Una risorsa **orfana** e' una directory in una directory di skill o di rule degli harness della
macchina che ne' il lock ne' `unmanaged:` conoscono: tipicamente una risorsa copiata a mano. In una
directory di skill una directory con un `plugin.json` e' un plugin orfano, le altre sono skill
orfane. `unmanaged: [skills/<name>]` protegge `<name>` in ogni directory di skill di ogni harness, e
cosi' `rules/<name>` e `plugins/<name>`. Un `.md` nudo direttamente sotto
`.claude/rules/` non e' un'orfana: `souk` non materializza mai quella forma, quindi e' per
costruzione una rule del progetto e il tool non la guarda.
`sync` **non la tocca**: la cancellazione di qualcosa che il tool non ha mai tracciato e' un'azione
esplicita (`souk sync --prune`).

La differenza fra orfana e unmanaged sta nel descrittore, e la fa il progetto in una riga: una
risorsa unmanaged e' dichiarata, quindi `--prune` la risparmia e `doctor` tace; un'orfana e' fuori
da ogni dichiarazione, quindi `doctor` la segnala e `--prune` la cancella.

`sync --check` ignora gli orfani: risponde a "descrittore, lock e albero sono coerenti?",
non a "questo progetto e' in salute?". Quest'ultima e' la domanda di `doctor`, che gli orfani li
segnala; chi vuole essere severo in CI mette entrambi i comandi.


### Le due zone al sync

`souk` non tiene traccia di quali file ha seminato, e non ne ha bisogno: la decisione e' presa
**file per file sul filesystem**, quindi la stessa operazione ripetuta n volte da n sviluppatori
converge senza stato.

| Zona | Cosa fa `sync` |
|---|---|
| `.souk/bundles/includes/`, `.souk/bundles/scripts/` | confronta il digest e, se diverge o manca, sovrascrive senza chiedere |
| `.souk/bundles/Taskfile.yaml` (aggregatore) | lo rigenera dal descrittore, sempre |
| blocco `# souk:begin`/`# souk:end` nel `Taskfile.yaml` del progetto | lo riscrive; tutto il resto del file sopravvive byte per byte |
| `<resources_dir>/<name>/` | scrive **solo i file che mancano**; quelli che ci sono non li guarda |

Non c'e' nessuna policy da scegliere e nessun prompt: il regime lo dichiara chi scrive il bundle,
mettendo un file in `scripts/` o in `resources/` (sezione 4), e vale identico in ogni progetto che
lo installa.

I file seminati **non entrano mai** nel giudizio di `sync --check`: sono del progetto, e non esiste
un digest che li copra. Chi vuole sapere cosa e' cambiato upstream in un bundle guarda il diff di
`.souk/bundles/` dopo un `souk update`, che e' la sola zona su cui la domanda ha senso.

Conseguenza: `sync` e' safe da eseguire sempre. Un bundle gia' installato e' un no-op che, al
massimo, aggiunge sotto `<resources_dir>/` i file nuovi comparsi upstream.

### Sottocomandi per tipo

Stesso set per `skills`, `rules` e `bundles`. I `presets` sono l'eccezione: vedi sotto.

```
souk skills ls                   # installati
souk skills ls -a                # disponibili nei registry convenzionali configurati
souk skills add <ref>...         # ref: nome --source <s> | url | url --include path
souk skills add <url> --all      # tutto quello che trova, come glob
souk skills add <ref> --as <n>   # rename: solo con una singola risorsa selezionata
souk skills rm <name>...
souk skills info <name>
souk skills update [<name>...]

souk rules add golang java --source default

souk bundles ls                  # dichiarati
souk bundles ls -a               # disponibili nei registry configurati
souk bundles add projects release --source default
souk bundles rm <name>...
souk bundles update [<name>...]

souk plugins ls                  # dichiarati
souk plugins ls -a               # pubblicati dai registry configurati, con la description del plugin.json
souk plugins add <name>... --source <s>   # name del plugin.json | --source <s> --include <dir> | --all
souk plugins rm <name>...        # cancella il plugin: i suoi hook smettono di girare
```

`plugins` ha solo `ls`, `add` e `rm`: niente `--as` (sezione 3), niente `info`, e `souk update`
muove i plugin insieme a tutto il resto. Due registry che pubblicano un plugin con lo stesso nome
si distinguono con `--source` e `--include`, che nomina la directory del plugin. `status`, `ls` e
`doctor` riportano un plugin con tipo `plugin`.

`bundles rm` cancella la zona managed del bundle - il suo include, i suoi script e la riga
nell'aggregatore - e **non cancella** cio' che il bundle aveva seminato sotto `<resources_dir>/`:
quei file sono del progetto, eventualmente modificati, e `souk` non cancella cio' che non possiede.
Il comando lo dichiara in output. Quando esce l'ultimo bundle, spariscono anche `.souk/bundles/` e
il blocco marcato nel `Taskfile.yaml`.

`souk update <name>` con un nome che esiste in due tipi (una skill `golang` e una rule `golang`) e'
exit 2, con rimando a `souk skills update golang` / `souk rules update golang`.

`update` **ri-risolve la ref di un source, non di una risorsa**: `ref` identifica il repo per intero
(sezione 3), quindi `souk skills update golang-review` sposta il `resolved` della entry
`(url, ref)` a cui quella skill appartiene, e con esso **tutte** le altre risorse dello stesso
source sulla stessa ref, rules e bundle compresi. Il nome passato seleziona il source da
ri-risolvere, non l'insieme che si muove. Il comando lo dichiara in output elencando le risorse
coinvolte, e in sessione interattiva chiede conferma quando sono piu' di una. Chi vuole aggiornare
una risorsa in modo indipendente la mette su una `ref` diversa: due entry di `sources`, due
`resolved`.

### Discovery in `add`

`add <url>` senza selezione esplicita apre una **scelta interattiva** su cio' che trova. Su un
registry convenzionale la lista viene dallo scan a profondita' 1; su un repo non convenzionale
(es. `github.com/mattpocock/skills`) da un walk dell'albero che marca ogni directory contenente un
`SKILL.md`, escludendo `.git/` e le dotdir, con tetto di profondita' 5 e un messaggio se viene
raggiunto.

`SKILL.md` e `plugin.json` sono i marcatori su cui la discovery si appoggia: una rule e' una
directory di markdown e non e' riconoscibile per conto suo, e un bundle lo sarebbe (ha un
`Taskfile.yaml` alla radice) ma su un repo non convenzionale nessuno lo cerca. Su repo non
convenzionali, quindi, rules e bundle richiedono `--include` esplicito.

La scelta interattiva e' un **albero** che si naviga da tastiera: frecce su e giu' per muoversi,
destra per aprire, sinistra per chiudere o salire al padre, spazio per selezionare, `/` per filtrare
per nome, ctrl+a per selezionare tutto cio' che e' visibile, invio per confermare, esc per annullare.
Selezionare un plugin o un registry seleziona tutte le risorse che contiene; un nodo selezionato in
parte mostra `[-]`. Una skill che sta sotto piu' plugin compare sotto ciascuno ed e' una sola
selezione. Nel picker delle skill selezionare un plugin seleziona le sue skill una per una,
installate in piano senza gli hook del plugin. Le risorse gia'
dichiarate compaiono marcate `installed` e non si selezionano. Sotto l'albero c'e' la descrizione
della riga sotto il cursore. Confermare senza nulla selezionato annulla.

- `add <url>` (o `--source`) senza selezione: l'albero di quella sorgente, plugin > skill (i
  plugin in ordine di nome, poi `altre`), o le risorse in piano se nessun plugin carica una skill
- `skills add` / `rules add` senza argomenti: l'albero di **tutti** i registry configurati,
  registry > plugin > skill (le rule non hanno plugin). I registry sono letti prima di aprirlo,
  dietro uno spinner; uno illeggibile e' un warning e resta fuori. All'apertura i registry sono
  aperti e i plugin chiusi. Viene scritta una entry long-form per ogni registry da cui si e' scelto
  qualcosa. In non-interattivo resta `missing-argument`
- `plugins add` senza argomenti: un picker **piatto**, una riga per plugin con nome e description
  sotto ogni registry. E' un comando a parte dal picker delle skill perche' cosi' il comando dice
  se gli hook arrivano o no

In non-interattivo (CI, pipe) `add <url>` senza selezione e' **exit 2**: stampa l'elenco di cio' che
ha trovato e suggerisce di ripetere con `--include <path>...` o `--all`.

`add` scrive nel descrittore i **path letterali** selezionati. Un glob viene scritto solo con
`--all` su un registry convenzionale (`include: ["skills/*"]`): sono due intenzioni diverse,
"queste tre" e "tutte quelle che ci sono", e la seconda e' un abbonamento che segue l'upstream al
prossimo `update`. Su un repo non convenzionale `--all` scrive invece i path letterali di **tutto
cio' che il picker avrebbe elencato**: li' un glob viene confrontato con la convenzione e non
selezionerebbe nulla.

`add` scrive sempre la **long-form**. Un nome senza `--source` e' exit 2, con il messaggio che
mostra l'invocazione con `--source`. Con un source il path lo trova il tool: `souk rules add golang
--source acme` scrive `include: [rules/golang]`, non `include: [golang]`; il nome di una skill si
cerca nel registry a qualunque profondita' (`skills/writing/changelog`), e un nome che il registry
non pubblica e' exit 2.

`--as <nome>` scrive `as:` sulla entry, quindi implica sempre la long-form ed e' ammesso solo quando
l'invocazione seleziona **una** risorsa: con piu' di un argomento, con `--all` o con un `--include`
che porta piu' path e' exit 2. Quando un `add` fallisce per collisione di nome (sezione 3), il
messaggio suggerisce di ripetere con `--as`.

### Presets

```
souk presets ls -a               # disponibili nei registry configurati
souk presets info <name>         # cosa espande: liste e registry richiesti
souk presets apply <name>...     # espande in souk.yaml, poi sync
souk presets apply <name> --dry-run   # diff su souk.yaml, nessuna scrittura
souk init --preset <ref>         # init con quel preset al posto del default; exit 2 se souk.yaml esiste gia'
souk init --no-preset            # init senza preset: registries: {}
souk presets apply <git-url>//<path>@<ref>   # preset per posizione (anche https://...yaml)
```

Meta' dei verbi standard non ha senso per un preset e va **rifiutata con un messaggio**, non
implementata a vuoto:

| Comando | Perche' no |
|---|---|
| `presets ls` | nessun preset e' "installato": vedi `souk skills ls` |
| `presets rm` | non c'e' niente da rimuovere: vedi `souk skills rm` / `rules rm` |
| `presets update` | un preset e' one-shot: ri-applicalo |
| `presets diff` | senza traccia nel lock non c'e' niente da confrontare: usa `apply --dry-run` |

### Registry

```
souk registry ls
souk registry add acme github.com/acme/claude-registry
souk registry rm acme
```

Non esiste `registry set-default`: `default` e' un alias come gli altri dentro `registries`, aggiunto
con `souk registry add` o da un preset e cambiato editando `souk.yaml`. Due alias con la stessa URL sono legali e no-op: la regola
di collisione riguarda i **nomi di risorsa**, non le URL.

Non esiste un comando `search`: con registry di questa taglia `ls -a` piu' un `grep` copre lo
stesso bisogno, e un secondo comando di discovery sarebbe una seconda listing da tenere d'accordo
con la prima.

`ls -a` copre solo i registry **convenzionali**. Per un source non convenzionale configurato stampa
una riga informativa che rimanda a `souk skills add <url>` per la discovery. `plugins ls -a` copre
anche un registry non convenzionale che pubblica un plugin: il `plugin.json` e' un marcatore che si
trova su qualunque repo.

### Flag globali

```
-C <dir>          root del progetto
--json            output machine-readable (per tutti i comandi di lettura)
--no-cache        ignora entrambe le cache: discovery e contenuto (sezione 2)
--force           consente le operazioni distruttive (overwrite)
--version         stampa la versione ed esce
-h / --help       stampa l'help del comando ed esce
-v / -q
```

### Help

`-h`/`--help` e' un flag globale, come `--version`: vale a ogni livello, e risponde **appena
comando e sottocomando sono risolti**, prima di qualunque validazione e prima di caricare o
scrivere qualcosa. Chi chiede aiuto e' chi non sa come si scrive il comando, quindi
`souk skills add --help --source` - invocazione malformata - stampa l'help ed esce **0**, non exit 2.

- Tre livelli: `souk --help` elenca i comandi, `souk skills --help` i sottocomandi del gruppo,
  `souk skills add --help` i flag di quel sottocomando. Ogni flag che un comando parsa e' un flag
  che il suo help pubblica: sono **una sola dichiarazione**, non due liste da tenere allineate
- Un comando di gruppo invocato senza sottocomando (`souk skills`) stampa il proprio help ed esce
  **0**. Vale per tutti e cinque i gruppi
- `souk help` e' l'help top-level e non prende argomenti: `souk help skills` e' exit 2 e rimanda a
  `souk skills --help`. Una sola grafia per una sola domanda
- `--help` non e' zittito da `-q`: un help e' una risposta che qualcuno ha chiesto
- Con `--json` l'help viaggia nell'envelope come ogni altra lettura: `command` e' `help` e `data`
  porta `{command, summary, usage, commands, subcommands, flags, globals}` - `commands` solo per
  l'help top-level - che e' cio' che serve a un agent
  per scoprire la CLI senza leggere questo documento
- Un sottocomando che il gruppo non ha e' exit 2 con l'help del gruppo su stderr, esattamente come
  un comando sconosciuto e' exit 2 con l'help top-level

`--json` ha un **envelope unico** per tutti i comandi che lo accettano, cosi' che uno script possa
distinguere risultato ed errore senza conoscere il comando:

```json
{"version": 1, "command": "skills ls", "data": {}, "diagnostics": [], "exit_code": 0}
```

`data` ha una forma per comando. `diagnostics` e' una lista di `{level, code, message, resource}` con
gli stessi tre livelli di `doctor` (`error`/`warning`/`info`) ed e' il canale di tutto cio' che in
modalita' testo va su stderr, `doctor` compreso: in `--json` il suo output *e'* `diagnostics`.
`exit_code` ripete l'exit code del processo, cosi' un consumatore che cattura solo stdout non lo
perde. Con `--json` nessun comando prompta mai: una selezione mancante e' exit 2 con l'elenco in
`data`, come in non-interattivo (sezione "Discovery in `add`").

`contribute --json` ha `data` = `{"resources": [{type, name, outcome, branch, url, reason, code}],
"dry_run": bool}`, dove `outcome` e' `pushed`, `would-push`, `skipped` o `failed`; `branch`, `url`,
`reason` e `code` compaiono solo quando hanno senso.

### Exit code

| Code | Significato |
|---|---|
| 0 | ok |
| 1 | out of sync / doctor con errori |
| 2 | errore di configurazione o di invocazione (descrittore invalido, root non trovata, flag incompatibili, selezione mancante) |
| 3 | errore di rete/risoluzione |
| 4 | conflitto che richiede intervento umano: solo `contribute`, quando il diff non si applica alla testa della `ref` (serve un `update`) |

`sync --check` con lock assente e' exit 1 (fuori sync), non 2.

### `status`

Una riga per risorsa dichiarata: managed, bundle e unmanaged. Colonna `stato`:
`ok | missing | drifted | unmanaged`. Colonna `origine`: `<ref>@<resolved abbreviato>` per un source
git, il `dir` del registry per un source per path, che non ha ne' ref ne' revisione risolta, e `-`
per una risorsa unmanaged, che non viene da nessuna parte.

Per una unmanaged non c'e' source da confrontare e non c'e' digest da cui divergere, quindi l'unica
domanda rimasta e' se la directory c'e': `unmanaged` se c'e', `missing` se non c'e'.

`status` e' un rendering del **descrittore**: una risorsa orfana non e' nel descrittore - ne' fra le
managed ne' fra le unmanaged - quindi non produce nessuna riga e non esiste uno stato `orphan`. Cio'
che il tool non traccia lo guarda solo `doctor` (sezione 8).

---

## 8. `souk doctor`

Diagnostica in tre categorie: **error** (exit 1), **warning**, **info**.

### Coerenza descrittore/filesystem

| Check | Livello |
|---|---|
| Skill o plugin in una directory di skill degli harness della macchina non presente nel descrittore (**orfana**) | warning |
| Rule in una directory di rule degli harness della macchina non presente nel descrittore (**orfana**) | warning |
| Risorsa nel descrittore ma assente dal filesystem (manca `sync`) | error |
| Digest della risorsa managed diverso dal lock (**alterata a mano**, anche se gia' committata) | warning |
| Risorsa dichiarata `unmanaged:` che sul filesystem non c'e' | warning |
| Risorsa nel descrittore che il registry per path non contiene piu' | error |
| Bundle dichiarato senza `Taskfile.yaml` alla radice | error |
| Due bundle installati che definiscono lo stesso nome di task | error |
| Blocco marcato assente dal `Taskfile.yaml` del progetto, o che non punta all'aggregatore | warning |
| `souk.lock` non coerente con `souk.yaml` | error |
| `souk.lock` non committato / assente | warning |
| Skill o rule managed con lo stesso nome di una installata a livello utente in una directory home degli harness della macchina | warning |
| Risorsa saltata da un harness della macchina | info |

`<resources_dir>/<name>/` non viene controllata affatto: appartiene al progetto.

Il check sulla **collisione di task** esiste perche' Task, di fronte a due bundle che definiscono lo
stesso nome, rifiuta di eseguire **qualunque** task, non solo quello in collisione. `doctor` lo
intercetta con un messaggio che nomina i due bundle, leggendo le chiavi `tasks:` dei taskfile
installati: e' un'analisi, e sta in `doctor`.

Il check sulle risorse **orfane** intercetta lo sviluppatore che copia una skill a mano invece di
aggiungerla al descrittore, cioe' il drift che il tool esiste per prevenire. Resta un warning e non un errore
perche' sperimentare in locale con una skill non ancora pubblicata e' legittimo, ed essendo `sync`
scoped al lock quella skill sopravvive ai sync. Fix suggeriti in output:

```
warning  skill "my-hack" presente in .claude/skills/ ma non in souk.yaml
         -> dichiarala del progetto, e souk la lascia stare:
              unmanaged:
                - skills/my-hack
         -> souk sync --prune          (cancella)
```

`unmanaged:` e' l'escape hatch: una riga nel descrittore (sezione 3), senza comandi di adozione ne'
directory speciali. Il warning sulla risorsa unmanaged assente e' l'altra meta' della stessa cosa,
ed e' un warning perche' la riparazione e' una scelta: o torna la directory, o va via la riga.

Il warning sul digest divergente dice quello che succedera': "verra' sovrascritta al prossimo sync,
con un diff visibile in git -> `souk sync --restore` per ripristinarla subito; per tenere la
modifica `souk contribute` la spinge come branch sul registry da cui viene, oppure togli la entry e
dichiara la destinazione `unmanaged`". Insieme al warning sugli orfani e' cio' che tiene in piedi "il tool e' il canale
unico".

Le tre strade sono simmetriche e coprono tutti i casi: una risorsa arriva da un registry, oppure e'
del progetto e lo dice, oppure `souk` la segnala finche' qualcuno decide quale delle due.

Il check sullo **shadowing** e' l'unica volta in cui `souk` guarda nella home dell'utente - le
directory home degli harness della macchina (sezione 2) - e lo fa in sola lettura: un harness carica
le risorse di utente e progetto insieme, quindi due omonime producono un comportamento che dipende
dalla macchina e che dal progetto e' invisibile. `souk` non puo' fare niente per risolverlo - la
home non e' sua (sezione 1) - quindi resta un warning che nomina entrambi i path e suggerisce `as`
(sezione 3) come rinomina lato progetto. Directory assenti o permessi mancanti: il check si salta in
silenzio, non e' un errore.

### Validita' degli artefatti

| Check | Livello |
|---|---|
| `SKILL.md` mancante in una skill | error |
| Frontmatter senza `name` o `description` | error |
| `name` del frontmatter diverso dal nome della directory (dopo la riscrittura di `as`, sezione 3) | error |
| `description` vuota o > 1024 char | warning |
| `SKILL.md` > 500 righe (rischio di non essere caricata bene) | warning |
| Rule di un registry senza `description` nel frontmatter del `README.md` (non descrivibile da `rules ls -a`) | warning |
| `paths` di una rule che non e' una lista di stringhe (Claude Code non la carica, in silenzio) | error |
| Symlink, path assoluti o path traversal (`../`) dentro una risorsa | error |
| Due file di una stessa risorsa, o due risorse di uno stesso tipo, che differiscono **solo per maiuscole/minuscole** (collidono su APFS e NTFS) | error |
| `${CLAUDE_PLUGIN_ROOT}/<path>` nominato da `hooks/hooks.json` o `.mcp.json` di un plugin installato e assente dal suo albero materializzato (l'hook fallisce) | warning |
| Plugin installato insieme a una delle sue skill installata da sola (Claude Code la carica due volte) | warning |

Il check su `${CLAUDE_PLUGIN_ROOT}` copre il limite dell'insieme materializzato (sezione 4): uno
script fuori da `scripts/`, `bin/` e dai path che il `plugin.json` nomina resta nel registry.

### Integrazione

| Check | Livello |
|---|---|
| Risorsa non committata ancora tracciata da git (il commit successivo la porta comunque): il messaggio stampa il comando `git rm -r --cached <path>` | warning |
| Risorsa committata elencata nel blocco souk di `.gitignore` (git non la vede) | warning |
| Una directory che `souk` scrive su questa macchina non coperta da `-text` in `.gitattributes` mentre la config di git puo' convertire i newline (fa divergere ogni `digest`, sezione 6) | warning |
| `core.filemode=false` mentre una risorsa managed contiene un file eseguibile (fa divergere il `digest` a ogni checkout, sezione 6) | warning |
| Registry non raggiungibile - **ogni** alias di `registries:`, non solo quelli che una entry nomina | warning |
| Entry con un glob, o plugin, che ne' il registry ne' il lock risolvono ancora a dei nomi (**deferred**) | info |

Il check su `core.filemode` non ha un `--fix`: cambiare la config git di un repo per conto
dell'utente non e' meccanico come riscrivere il blocco di `.gitignore`, e su un volume che non supporta
il bit di esecuzione la config e' corretta cosi' com'e'. Il warning nomina i file eseguibili
coinvolti e suggerisce `git update-index --chmod=+x` su ognuno.

`souk doctor --fix` risolve solo i check meccanici: riscrittura delle short-form in long-form
(sezione 3), `git rm -r --cached` su una risorsa non committata ancora tracciata (i file restano su
disco; `sync` non tocca mai l'indice), riscrittura del blocco souk di `.gitignore` quando elenca una
risorsa committata, e aggiunta a `.gitattributes` di `<dir>/** -text` per ogni directory che `souk`
scrive su questa macchina (`.claude/** -text` per la coppia `.claude/skills` e `.claude/rules`).
Non e' distruttiva, quindi `--fix` non richiede `--force`.

---

## 9. Sicurezza

- **`souk` non esegue mai codice.** Scrive file e basta: non c'e' hook di post-install e non c'e'
  niente da renderizzare: installare una risorsa da un registry di terzi equivale a un `git clone`
- **Gli script di un bundle li esegue Task, non `souk`**, e solo quando qualcuno lancia il task che
  li chiama. Sono codice di terze parti che entra nel repo committato: si legge in diff e si
  revisiona in code review, come qualunque dipendenza vendorizzata. Per questo `scripts/` sta nella
  zona **managed**: quello che gira e' esattamente quello che il registry pubblica al `resolved`
  pinnato, e il `digest` lo dimostra
- **Hook, server MCP e mod di un plugin li esegue Claude Code, non `souk`**, alla sessione. Stesso
  regime degli script di un bundle: codice di terze parti committato, managed, coperto dal
  `digest`. Claude Code carica un plugin solo dopo che la cartella e' stata accettata nel dialogo di
  workspace trust, e ogni server MCP chiede la propria approvazione: `souk` non risponde a nessuno
  dei due
- Estrazione con validazione dei path: rifiuto di `..`, path assoluti, symlink fuori dal target
- `resolved` sempre a commit sha: il lock e' pinnato, un tag riscritto upstream non passa inosservato
- `digest` dell'albero materializzato: `doctor` rileva una risorsa managed alterata nella storia
  del repo, che per git e' un commit come tutti gli altri
- Registry privati: autenticazione delegata a git (ssh agent, credential helper). `souk` non
  gestisce ne' memorizza credenziali
- Nessuna telemetria

---

## 10. Fuori scope

Non fa parte di questa specifica:

- **Hook, server MCP, agent, comandi, output style, temi, monitor, workflow e server LSP come
  risorse a se'**: viaggiano dentro un plugin (sezione 4), e `souk` non scrive in
  `.claude/settings.json` ne' in `.mcp.json`
- **Git hook** (`.githooks/`): vivono fuori da `.claude/` e appartengono ai bundle
- **Rule dentro un plugin**: Claude Code non ne carica, e le rule restano un tipo a se'
- **Rinomina di un plugin** all'installazione
- **Risposta al dialogo di workspace trust** o alle approvazioni dei server MCP per conto
  dell'utente
- **Hook `SessionStart`** che avvisa quando il progetto e' fuori sync
- **Riconciliazione dei file seminati**: un bundle semina, e da quel momento quei file sono del
  progetto. Portarci un aggiornamento upstream richiederebbe una terza zona, managed e
  non-taskfile
- **Nome pubblico** e distribuzione opensource
- **Nesting dei preset** (`extends`) e **preset come riferimento vivo** in `souk.yaml`
- **`souk presets lint`** per chi scrive registry: validazione dello schema di un preset fuori dal
  contesto di un progetto
- **Profili attivabili** dentro un singolo progetto
- **Discovery di rules e bundle su repo non convenzionali**: per una rule manca un marcatore
  affidabile; per un bundle il marcatore c'e' (`Taskfile.yaml`) ma nessuno lo cerca fuori dalla
  convenzione
- **`souk bundles info`**: i bundle si descrivono con `souk bundles ls -a`
- **Rules e plugin per harness diversi da Claude Code**: le skill arrivano a ogni harness della
  macchina (sezione 2), perche' `SKILL.md` e' lo stesso formato ovunque. Un plugin e' un plugin di
  Claude Code, e solo Claude Code legge le rule da una directory: Codex e gli altri leggono le
  istruzioni da `AGENTS.md`, e supportarli significherebbe scrivere un blocco delimitato dentro un
  file di prosa dell'utente. Ogni altro harness le salta, e `sync` lo dice con una riga per risorsa
  e harness (`skipped plugin polaris-quality for codex: codex does not load Claude Code plugins`,
  `skipped rule commit-style for codex: codex does not load rules`); `doctor` la ripete come info.
  Un harness `custom` con `rules:` riceve anche le rule
- **Composizione di contenuto** (una risorsa generata concatenando il corpo di piu' skill). I preset
  compongono **dichiarazioni**; questa comporrebbe **file**, ed e' una feature di autoring che
  starebbe nel registry, non nel package manager. Se mai, va guardata insieme ai preset

Escluso e non in lista, con la motivazione:

- **npm (o qualunque altro registry a pacchetti) come source**: introdurrebbe un secondo modello di
  versioning (semver, range, dist-tag) accanto alla ref git, che la sezione 3 rifiuta per intero
- **Selettori per macchina** (installa questa rule solo su questo host): il descrittore e' committato
  e condiviso, e dice cosa serve al progetto. L'unica scelta per macchina e' quali harness lo
  ricevono, in `.souk/local.yaml`; `souk` non scrive nella home dell'utente
- **Glob in `unmanaged:`**: la lista e' esattamente cio' che `--prune` risparmia, e un pattern
  farebbe dipendere la sopravvivenza di una directory da un match invece che da una riga scritta
  da qualcuno (sezione 3)

Limiti accettati del design dei bundle:

- **Un chart Helm sta fra le risorse seminate**, perche' il progetto lo estende: e' del progetto dal
  primo sync, e un aggiornamento centrale passa per la stessa terza zona di cui sopra
- **Un bundle e' un taskfile.** Qualcosa di piu' grande sono piu' bundle, e un preset li ricompone
  in una riga di `souk.yaml`
- **Ogni bundle porta i propri prerequisiti**, anche a costo di qualche riga duplicata: le
  dipendenze fra bundle restano fuori, e con loro l'accoppiamento che porterebbero
- **Il blocco marcato e' l'unico posto in cui `souk` edita un file che non possiede**, e un progetto
  che lo cancella se lo ritrova al sync successivo
