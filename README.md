# rclicli

Gestionnaire de fichiers en mode texte, à deux panneaux (style Midnight Commander), au-dessus de [rclone](https://rclone.org).
Chaque panneau affiche un remote rclone (S3, Drive, Mega, SFTP…) ou le disque local ; on copie, déplace et supprime d'un panneau à l'autre.

```
╭─ scw:bucket/photos ───────╮┃╭─ /home/moi ──────────────╮
│ ../                 <UP>  │┃│ ../                <UP>  │
│ 2024/              <DIR>  │┃│ Documents/        <DIR>  │
│ a.jpg               2.1M  │┃│ notes.txt           4K   │
╰───────────────────────────╯┃╰──────────────────────────╯
 1 job(s) actif(s) 43% 12.0M/s
F1Aide F2Remote F5Copier F6Déplacer F7Mkdir F8Suppr F9Jobs F10Quitter
```

## Installation

Prérequis : Go ≥ 1.26 et `rclone` dans le `PATH` (avec des remotes configurés via `rclone config`).

```bash
go install github.com/petikvx/rclicli@latest
# ou
git clone https://github.com/petikvx/rclicli && cd rclicli && go build
```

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
| `Entrée` / `←` `Retour arrière` | ouvrir un dossier / remonter |
| `Espace` / `Ins`, `*` | sélectionner / inverser la sélection |
| `F2` / `r` | choisir le remote du panneau (avec son type) ou le disque local |
| `=` | même emplacement dans l'autre panneau |
| `F5` / `c` | copier vers l'autre panneau |
| `F6` / `m` | déplacer vers l'autre panneau |
| `F7` / `n` | créer un dossier |
| `F8` / `d` | supprimer (dossiers : avec tout leur contenu) |
| `F9` / `J` | jobs : progression, vitesse, ETA ; `s` stoppe, `x` efface les terminés |
| `Ctrl+R` | rafraîchir |
| `F1` / `?` | aide |
| `F10` / `q` | quitter |

## Fonctionnement

Au démarrage, rclicli lance `rclone rcd` sur un port local aléatoire, protégé par un identifiant/mot de passe générés à chaque lancement, et pilote rclone via son [API rc](https://rclone.org/rc/). Les transferts tournent en jobs asynchrones suivis dans la vue `F9`. Le démon est arrêté à la sortie.

## Feuille de route

- dialogue sync / bisync avec les options rclone (dry-run, filtres, transfers, checksum…)
- renommage, visualisation de fichiers
- dialogues affichés par-dessus les panneaux

## Licence

[MIT](LICENSE)
