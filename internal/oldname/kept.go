package oldname

// What a person might have typed long before the product had another name. It is
// theirs, and is shown and sent as they typed it.
const (
	TypedFormName = "dsforms feedback"
	TypedSender   = "DSForms at Acme <hello@dsforms.example>"
)

// DataFile is where every install made before the new name has its data, when no
// path is set.
const DataFile = "/data/dsforms.db"

// MenuSetting is the setting of a collapsed menu as a browser holds it from
// before the new name. The names of the two cookies of then are beside the new
// ones, as auth.OldCookieName and flash.OldCookieName.
const MenuSetting = "dsforms.rail"

// List is every place that keeps the old name. A place that is not here, or
// that says more than its entry does, fails the search.
var List = []Kept{
	// History, and the search itself.
	{Place: "CHANGELOG.md", Text: Everything, Reason: "it tells what happened under the old name"},
	{Place: "docs/design/", Text: Everything, Reason: "design notes of versions that had the old name"},
	{Place: "reference/", Text: Everything, Reason: "the design the old look was made from"},
	{Place: "planning/", Text: Everything, Reason: "plans that speak of the old name and of the change"},
	{Place: "internal/oldname/", Text: Everything, Reason: "this list, and the tests of the search"},

	// What an existing install depends on.
	{Place: "internal/config/dbpath.go", Text: `"dsforms.db"`, Reason: "an existing install's data file keeps its name (GRD-D4)"},
	{Place: "internal/config/dbpath_test.go", Text: `"dsforms.db`, Reason: "the data file of an existing install, and its parked copy (GRD-D4)"},
	{Place: "datafile_test.go", Text: `"dsforms.db`, Reason: "the data file of an existing install, and its parked copy (GRD-D4)"},
	{Place: "datafile_test.go", Text: `data/dsforms.db`, Reason: "a refusal names the files it found (GRD-AC9)"},
	{Place: "datafile_test.go", Text: `"dsforms-import-1.db`, Reason: "an upload an earlier version left behind"},
	{Place: "datafile_test.go", Text: `"dsforms-backup-`, Reason: "a backup made by command (GRD-D13)"},
	{Place: "testdata/upgrade/", Text: Everything, Reason: "what the versions with the old name made, and the script that ran them (GRD-R3)"},
	{Place: "upgrading_test.go", Text: Everything, Reason: "holds the upgrade guide to what an install made before the new name has (GRD-R9)"},
	{Place: "upgrading_steps_test.go", Text: Everything, Reason: "takes the guide's steps from a container of the old image to the new one and back (GRD-R9)"},
	{Place: "upgrading_changes_test.go", Text: "SMTP_FROM=DSForms <", Reason: "holds the guide to what it says of a sender's name that an install has set (GRD-R9)"},
	{Place: "release_test.go", Text: Everything, Reason: "holds a release to both names of the image (GRD-R7, GRD-D11)"},
	{Place: "commands_test.go", Text: `exec dsforms`, Reason: "commands in a schedule name the service (GRD-D12)"},
	{Place: "commands_test.go", Text: `./dsforms `, Reason: "the commands of the 1.3.0 guide (GRD-R6)"},
	{Place: "commands_test.go", Text: `"dsforms"`, Reason: "the old command name, and the service (GRD-R6, GRD-D12)"},
	{Place: "commands_test.go", Text: `^dsforms-backup-`, Reason: "holds those backups to their start (GRD-D13)"},
	{Place: "internal/cli/backup_test.go", Text: `^dsforms-backup-`, Reason: "holds those backups to their start (GRD-D13)"},
	{Place: "internal/cli/backup_test.go", Text: `"dsforms-backup-"`, Reason: "what a script takes for a backup (GRD-D13)"},
	{Place: "internal/cli/backup.go", Text: `-dsforms-backup-[0-9]`, Reason: "finds the unfinished copies of those backups (GRD-D13)"},
	{Place: "internal/cli/backup.go", Text: `"dsforms-backup-%s.db"`, Reason: "scripts look for backups made by the command by this start (GRD-D13)"},
	{Place: "name_test.go", Text: `"dsforms-backup-*.db"`, Reason: "holds those backups to their start (GRD-D13)"},
	{Place: "internal/mail/mail_test.go", Text: `"[DSForms] New submission: Contact"`, Reason: "a form's name that looks like the old subject (GRD-D7)"},
	{Place: "Dockerfile", Text: "/app/dsforms", Reason: "the link from the program's earlier name, which existing installs run (GRD-R6)"},
	{Place: "docs/configuration.md", Text: "`/data/dsforms.db`", Reason: "an existing install's data file keeps its name (GRD-D4)"},
	{Place: "docs/operations.md", Text: "has `dsforms.db`", Reason: "an existing install's data file keeps its name (GRD-D4)"},
	{Place: ".env.example", Text: "is /data/dsforms.db", Reason: "an existing install's data file keeps its name (GRD-D4)"},
	{Place: "docker-compose.yml", Text: "\n  dsforms:", Reason: "commands in a schedule name the service (GRD-D12)"},
	{Place: "docker-compose.dev.yml", Text: "\n  dsforms:", Reason: "the service of docker-compose.yml (GRD-D12)"},
	{Place: "docs/deployment.md", Text: "\n  dsforms:", Reason: "the service keeps its name (GRD-D12)"},
	{Place: "docs/deployment.md", Text: "dsforms_data:", Reason: "another volume name would start an install empty (GRD-D12)"},
	{Place: "README.md", Text: "dsforms_data:/data", Reason: "another volume name would start an install empty (GRD-D12)"},
	{Place: "templates/web_selfhost.html", Text: "dsforms_data:/data", Reason: "the website shows the command of the README, and another volume name would start an install empty (GRD-D12)"},
	{Place: ".env.example", Text: "docker compose exec dsforms", Reason: "the service keeps its name (GRD-D12)"},
	{Place: "docs/mcp.md", Text: "docker compose exec dsforms", Reason: "the service keeps its name (GRD-D12)"},
	{Place: "docs/operations.md", Text: "docker compose exec dsforms", Reason: "the service keeps its name (GRD-D12)"},
	{Place: "internal/backup/backup.go", Text: "`dsforms-import-[0-9]", Reason: "an upload an earlier version left behind is found by this name"},
	{Place: "internal/backup/leftovers_test.go", Text: `"dsforms-import-`, Reason: "uploads an earlier version left behind"},
	{Place: "internal/backup/leftovers_test.go", Text: `"dsforms.db`, Reason: "the sweep must leave an existing install's database, log and parked copy (GRD-D4)"},
	{Place: "internal/backup/leftovers_test.go", Text: `"dsforms-backup-`, Reason: "the sweep must leave backups made by the command (GRD-D13)"},
	{Place: "internal/backup/sweep_test.go", Text: `"dsforms-import-`, Reason: "an upload an earlier version left behind"},
	{Place: "internal/handler/page_test.go", Text: `"dsforms.db"`, Reason: "the page names the file an existing install really uses (GRD-D4)"},
	{Place: "password_strength_test.go", Text: `"DSFORMS_`, Reason: "settings under either name must not weaken a password"},

	{Place: "e2e/look.spec.ts", Text: `'dsforms.rail'`, Reason: "a menu collapsed before the new name stays collapsed"},

	// The image's old name, still published, and the guide for who comes from it.
	{Place: ".github/workflows/docker-publish.yml", Text: "ghcr.io/barancezayirli/dsforms", Reason: "a release is also published under the old image name (GRD-D11)"},
	{Place: "docs/deployment.md", Text: "ghcr.io/barancezayirli/dsforms`", Reason: "says the old image name is still published (GRD-D11)"},
	{Place: "docs/deployment.md", Text: "from DSForms", Reason: "leads whoever has the old name to the guide (GRD-R9)"},
	{Place: "README.md", Text: "from DSForms", Reason: "leads whoever has the old name to the guide (GRD-R9)"},
	{Place: "README.md", Text: "From DSForms to Formward", Reason: "what the upgrade guide is for (GRD-R9)"},
	{Place: ".claude/skills/release/SKILL.md", Text: "ghcr.io/barancezayirli/dsforms:", Reason: "a release is checked under both image names (GRD-D11)"},
	{Place: "docs/upgrading.md", Text: "SMTP_FROM=DSForms <", Reason: "the sender's name that the example settings of an older version had (GRD-R9)"},
	{Place: "docs/upgrading.md", Text: "DSForms is now called", Reason: "says which product this was (GRD-R9)"},
	{Place: "docs/upgrading.md", Text: "ghcr.io/barancezayirli/dsforms", Reason: "the old image name: still published, and the way back (GRD-D11)"},
	{Place: "docs/upgrading.md", Text: "--name dsforms", Reason: "the container keeps the name an install has (GRD-D12)"},
	{Place: "docs/upgrading.md", Text: "docker stop dsforms", Reason: "the container of an install made before"},
	{Place: "docs/upgrading.md", Text: "docker rm dsforms", Reason: "the container of an install made before"},
	{Place: "docs/upgrading.md", Text: "docker rename dsforms", Reason: "the old container is set aside under another name, and gets its own back"},
	{Place: "docs/upgrading.md", Text: "docker start dsforms", Reason: "the container keeps the name an install has (GRD-D12)"},
	{Place: "docs/upgrading.md", Text: "dsforms-old", Reason: "the old container, while the new one is tried"},
	{Place: "docs/upgrading.md", Text: "dsforms-new", Reason: "the new container, while going back"},
	{Place: "docs/upgrading.md", Text: "dsforms-old dsforms", Reason: "the old container gets its name back"},
	{Place: "docs/upgrading.md", Text: "web dsforms", Reason: "a container with another name takes the old name for the upgrade (GRD-D12)"},
	{Place: "docs/upgrading.md", Text: "compose ps -q dsforms", Reason: "the service keeps its name (GRD-D12)"},
	{Place: "docs/upgrading.md", Text: "--volumes-from dsforms ", Reason: "the container that has the data, while going back"},
	{Place: "docs/upgrading.md", Text: "' dsforms) ghcr.io", Reason: "the container whose settings are read, while going back"},
	{Place: "docs/upgrading.md", Text: "dsforms-new dsforms", Reason: "the new container gets the old name back after an error"},
	{Place: "docs/upgrading.md", Text: "{{end}}' dsforms", Reason: "the container of an install made before"},
	{Place: "docs/upgrading.md", Text: "cp dsforms:/data", Reason: "the container of an install made before"},
	{Place: "docs/upgrading.md", Text: "exec -e BACKUP_LOCAL_DIR=/data/backups dsforms", Reason: "the container and the service keep their names (GRD-D12)"},
	{Place: "docs/upgrading.md", Text: "`dsforms`", Reason: "the service and the container keep their names (GRD-D12)"},
	{Place: "docs/upgrading.md", Text: "./dsforms", Reason: "the version before has only the old command (GRD-R6)"},
	{Place: "docs/upgrading.md", Text: "dsforms_data", Reason: "another volume name would start an install empty (GRD-D12)"},
	{Place: "docs/upgrading.md", Text: "/data/dsforms.db", Reason: "an existing install's data file keeps its name (GRD-D4)"},
	{Place: "docs/upgrading.md", Text: "[DSForms] New submission", Reason: "the old subject, which a mail filter has (GRD-D7)"},
	{Place: "docs/upgrading.md", Text: "dsforms: 3 submissions", Reason: "the old subject of the daily summary (GRD-D7)"},
	{Place: "docs/upgrading.md", Text: "`dsforms-backup-`", Reason: "backups made by command keep this start (GRD-D13)"},

	// What a browser holds.
	{Place: "internal/auth/auth.go", Text: `"dsforms_session"`, Reason: "signing in or out ends the session a browser has under this name (GRD-D5)"},
	{Place: "internal/flash/flash.go", Text: `"dsforms_flash"`, Reason: "signing in or out removes the notice a browser has under this name (GRD-D5)"},
	{Place: "templates/base.html", Text: `'dsforms.rail'`, Reason: "a menu collapsed before the new name is read once, and stays collapsed"},
}
