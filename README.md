# rclicli

Gestionnaire de fichiers en mode texte, à deux panneaux (style Midnight Commander), au-dessus de [rclone](https://rclone.org).
Chaque panneau affiche un remote rclone (S3, Drive, Mega, SFTP…) ou le disque local ; on copie, déplace et supprime d'un panneau à l'autre.

```
╭─ scw:bucket/photos ── nom ↑ ─╮┃╭─ /home/moi ──────── nom ↑ ─╮
│ ../                    <UP>  │┃│ ../                  <UP>  │
│ 2024/                 <DIR>  │┃│ Documents/          <DIR>  │
│ a.jpg                  2.1M  │┃│ notes.txt             4K   │
╰──────────────────────────────╯┃╰────────────────────────────╯
 1 job(s) actif(s) 43% 12.0M/s
 ?  Aide  /  Filtre  t  Tri  r  Remote  l  Logs  s  Sync  c  Copier  m  Déplacer  e  Renommer  d  Suppr  j  Jobs  q  Quitter
```

## Installation

Prérequis : Go ≥ 1.26 et `rclone` dans le `PATH` (avec des remotes configurés via `rclone config`).

```bash
go install github.com/petikvx/rclicli@latest
# ou
git clone https://github.com/petikvx/rclicli && cd rclicli && go build
```

### Paquet Debian / Ubuntu (amd64)

```bash
make deb                              # → dist/rclicli_0.1.0_amd64.deb
make deb VERSION=1.2.0                # autre numéro de version
sudo apt install ./dist/rclicli_*.deb # installe aussi rclone s'il manque
```

Le binaire est statique : le paquet s'installe sur n'importe quelle distribution Debian/Ubuntu amd64. Attention, le `rclone` des dépôts de Debian stable est ancien (1.60) : plusieurs options de bisync (`--conflict-resolve`, `--resilient`…) demandent une version plus récente, à installer depuis [rclone.org](https://rclone.org/install/).

## Utilisation

```bash
rclicli                              # gauche = dossier courant, droite = ~
rclicli /home/moi scw:bucket/photos  # deux emplacements au choix
rclicli --config /autre/rclone.conf  # autre fichier de config
rclicli --rclone /chemin/vers/rclone # autre binaire rclone
```

| Touche | Action |
|---|---|
| `Tab` | changer de panneau |
| `↑` `↓` `PgUp` `PgDn` `Home` `End` | se déplacer |
| `Entrée` / `→` | ouvrir un dossier |
| `←` / `Retour arrière` | dossier parent |
| `Espace` / `Ins` | sélectionner |
| `a` / `*` | inverser la sélection |
| `/` / `Ctrl+S` | filtrer le panneau actif (glob ex. `*.jpg`, vide = tout) |
| `t` | cycler le tri (`nom` / `taille` / `date`, `↑` / `↓`) |
| `r` | choisir le remote du panneau ou le disque local |
| `c` | copier vers l'autre panneau |
| `m` | déplacer vers l'autre panneau (supprime le dossier source s'il est vide) |
| `e` | renommer le fichier ou dossier sous le curseur (dialogue) |
| `k` | copier le nom du fichier au presse-papiers et le supprimer |
| `u` | renommer le fichier sous le curseur avec le nom du presse-papiers |
| `n` | nouveau dossier (place le curseur dessus après création) |
| `d` / `Suppr` | supprimer (dossiers : avec tout leur contenu) |
| `s` | dialogue copy / sync / bisync avec options |
| `=` | même emplacement dans l'autre panneau |
| `Ctrl+R` | rafraîchir le listing |
| `j` | jobs : progression, vitesse, ETA ; `s` stoppe, `x` efface les terminés |
| `l` | logs de rclone (résultat détaillé des dry-run, erreurs) |
| `?` | aide |
| `q` | quitter |

Les touches `F1`–`F10` façon Midnight Commander fonctionnent aussi.

### Souris

- **Panneaux** : clic gauche pour changer de panneau et sélectionner une entrée ; **double-clic gauche** pour entrer dans un dossier (ou `..`) ; `Ctrl+clic` / `Shift+clic` pour la multi-sélection individuelle ou par plage ; **molette** pour défiler.
- **En-tête des panneaux** : clic sur le chemin pour ouvrir **Remote**, clic sur le badge de tri (`nom ↑`, `taille ↓`, `date ↑`) pour changer le tri.
- **Menu contextuel (clic droit)** : *Ouvrir*, *Copier*, *Déplacer*, *Renommer*, *Sélectionner*, *Supprimer*, *Nouveau dossier*, *Synchroniser…*, *Choisir remote…*, *Rafraîchir* (pilotable au clic, à la molette et au clavier).
- **Zone Jobs** : clic gauche pour ouvrir la vue détaillée des jobs.
- **Dialogues & vues** : sélection directe par clic/molette dans **Remote**, cases/champs/actions dans **Sync**, boutons cliquables dans les confirmations (`oui`/`non`, `quitter`/`rester`) et saisies (`valider`/`annuler`), clic pour fermer **Aide**, molette et sélection dans **Jobs** / **Logs**.
- **Barre du bas** : clics directs sur `Aide`, `Filtre`, `Tri`, `Remote`, `Logs`, `Sync`, `Jobs`, `Suivre`, `Retour` et `Fermer` (les actions destructives restent volontairement non cliquables).

*(Pour sélectionner du texte dans le terminal, maintenez `Shift` enfoncé.)*

## Sync / bisync (`s`)

Le dialogue prend le panneau actif comme source et l'autre comme destination (`⇄` pour inverser). Options disponibles :

- **mode** : `copy`, `sync` (la destination devient identique à la source) ou `bisync` (synchronisation dans les deux sens)
- **dry-run**, coché par défaut : on voit dans les logs (`l`) ce qui serait copié ou supprimé, sans rien toucher
- **comparaison** : `--checksum`, `--size-only`, `--ignore-existing`, `--update`
- **performances** : `--transfers`, `--checkers`
- **filtres** : `--include`, `--exclude`, `--max-age`, `--min-size`, `--max-size`, `--create-empty-src-dirs`
- **sync** : `--delete-after|during|before`, `--delete-excluded`, `--track-renames`, `--max-delete`, `--backup-dir`
- **bisync** : `--resync` (obligatoire au premier lancement), `--conflict-resolve`, `--max-delete` (%), `--force`, `--resilient`, `--check-access`

La commande `rclone` équivalente s'affiche en direct sous le formulaire. Un sync ou un bisync réel (sans dry-run) demande une confirmation.

## Fonctionnement

Au démarrage, rclicli lance `rclone rcd` sur un port local aléatoire, protégé par un identifiant/mot de passe générés à chaque lancement, et pilote rclone via son [API rc](https://rclone.org/rc/). Les transferts tournent en jobs asynchrones, affichés en direct dans la zone **Jobs** en bas de l'écran (progression, vitesse, ETA, fichiers en cours) ; `j` (ou un clic sur la zone) ouvre la vue détaillée pour stopper un job ou effacer les terminés. Lors du déplacement ou du renommage d'un dossier, rclicli appelle `operations/rmdirs` (`leaveRoot: false`) une fois le job terminé avec succès afin de supprimer le dossier source uniquement s'il est vide. Le démon est arrêté à la sortie.

## Feuille de route

- visualisation de fichiers

## Licence

[MIT](LICENSE) — Copyright PetiK 2026
