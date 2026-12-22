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
	{Place: "internal/config/config.go", Text: `"/data/dsforms.db"`, Reason: "an existing install's data file keeps its name (GRD-D4)"},
	{Place: "internal/config/dbpath_test.go", Text: `"dsforms.db`, Reason: "the data file of an existing install, and its parked copy (GRD-D4)"},
	{Place: "datafile_test.go", Text: `"dsforms.db`, Reason: "the data file of an existing install, and its parked copy (GRD-D4)"},
	{Place: "datafile_test.go", Text: `data/dsforms.db`, Reason: "a refusal names the files it found (GRD-AC9)"},
	{Place: "datafile_test.go", Text: `"dsforms-import-1.db`, Reason: "an upload an earlier version left behind"},
	{Place: "datafile_test.go", Text: `"dsforms-backup-`, Reason: "a backup made by command (GRD-D13)"},
	{Place: "commands_test.go", Text: `exec dsforms`, Reason: "commands in a schedule name the service (GRD-D12)"},
	{Place: "commands_test.go", Text: `./dsforms `, Reason: "the commands of the 1.3.0 guide (GRD-R6)"},
	{Place: "commands_test.go", Text: `"dsforms"`, Reason: "the old command name, and the service (GRD-R6, GRD-D12)"},
	{Place: "commands_test.go", Text: `^dsforms-backup-`, Reason: "holds those backups to their start (GRD-D13)"},
	{Place: "internal/cli/cli_test.go", Text: `^dsforms-backup-`, Reason: "holds those backups to their start (GRD-D13)"},
	{Place: "internal/cli/backup.go", Text: `"dsforms-backup-%s.db"`, Reason: "scripts look for backups made by the command by this start (GRD-D13)"},
	{Place: "name_test.go", Text: `"dsforms-backup-*.db"`, Reason: "holds those backups to their start (GRD-D13)"},
	{Place: "internal/mail/mail_test.go", Text: `"[DSForms] New submission: Contact"`, Reason: "a form's name that looks like the old subject (GRD-D7)"},
	{Place: "docker-compose.yml", Text: "\n  dsforms:", Reason: "commands in a schedule name the service (GRD-D12)"},
	{Place: "docker-compose.dev.yml", Text: "\n  dsforms:", Reason: "the service of docker-compose.yml (GRD-D12)"},
	{Place: "docs/deployment.md", Text: "\n  dsforms:", Reason: "the service keeps its name (GRD-D12)"},
	{Place: "docs/deployment.md", Text: "dsforms_data:", Reason: "another volume name would start an install empty (GRD-D12)"},
	{Place: "README.md", Text: "dsforms_data:/data", Reason: "another volume name would start an install empty (GRD-D12)"},
	{Place: ".env.example", Text: "docker compose exec dsforms", Reason: "the service keeps its name (GRD-D12)"},
	{Place: "docs/mcp.md", Text: "docker compose exec dsforms", Reason: "the service keeps its name (GRD-D12)"},
	{Place: "docs/operations.md", Text: "docker compose exec dsforms", Reason: "the service keeps its name (GRD-D12)"},
	{Place: "internal/backup/backup.go", Text: `"dsforms-import-*.db"`, Reason: "an upload an earlier version left behind is found by this name"},
	{Place: "internal/backup/backup_test.go", Text: `"dsforms-import-`, Reason: "uploads an earlier version left behind"},
	{Place: "internal/backup/restore_test.go", Text: `"dsforms-import-`, Reason: "uploads an earlier version left behind"},
	{Place: "static/app.css", Text: "reference/design_handoff_dsforms_admin/", Reason: "the name of a folder that is history"},
	{Place: "internal/backup/restore_test.go", Text: `"dsforms.db`, Reason: "the sweep must leave an existing install's database, log and parked copy (GRD-D4)"},
	{Place: "internal/backup/restore_test.go", Text: `"dsforms-backup-`, Reason: "the sweep must leave backups made by the command (GRD-D13)"},
	{Place: "internal/handler/page_test.go", Text: `"dsforms.db"`, Reason: "the page names the file an existing install really uses (GRD-D4)"},
	{Place: "password_strength_test.go", Text: `"DSFORMS_`, Reason: "settings under either name must not weaken a password"},

	// For now: the data path, the program, and the commands in the guides.
	{Place: "internal/cli/user.go", Text: `"/data/dsforms.db"`, Until: "T6", Reason: "each command has its own copy of the data path until there is one"},
	{Place: "internal/cli/backup.go", Text: `"/data/dsforms.db"`, Until: "T6", Reason: "each command has its own copy of the data path until there is one"},
	{Place: "internal/cli/token.go", Text: `"/data/dsforms.db"`, Until: "T6", Reason: "each command has its own copy of the data path until there is one"},
	{Place: "internal/handler/backup.go", Text: `"dsforms-import-*.db"`, Until: "T6", Reason: "the cleanup at the start looks for this name only"},
	{Place: "Dockerfile", Text: "-o dsforms .", Until: "T6", Reason: "the program is renamed together with the link from its old name"},
	{Place: "Dockerfile", Text: "/app/dsforms .", Until: "T6", Reason: "the program is renamed together with the link from its old name"},
	{Place: "Dockerfile", Text: `"./dsforms"`, Until: "T6", Reason: "the program is renamed together with the link from its old name"},
	{Place: ".env.example", Text: "DB_PATH=/data/dsforms.db", Until: "T6", Reason: "the data path"},
	{Place: ".env.example", Text: "./dsforms ", Until: "T6", Reason: "the program's name in the image"},
	{Place: ".env.example", Text: "#   dsforms token create", Until: "T6", Reason: "the program's name in the image"},
	{Place: "docs/configuration.md", Text: "`/data/dsforms.db`", Until: "T6", Reason: "the data path"},
	{Place: "docs/mcp.md", Text: "./dsforms ", Until: "T6", Reason: "the program's name in the image"},
	{Place: "docs/operations.md", Text: "./dsforms ", Until: "T6", Reason: "the program's name in the image"},
	{Place: "docs/operations.md", Text: "`dsforms backup create`", Until: "T6", Reason: "the program's name in the image"},
	{Place: "docs/operations.md", Text: "`dsforms.db", Until: "T6", Reason: "the data file's name"},
	{Place: "docs/index.html", Text: ">dsforms user add<", Until: "T6", Reason: "the program's name in the image"},
	{Place: "README.md", Text: "--name dsforms ", Until: "T6", Reason: "part of the guide's command"},

	// For now: the image, which is published under one name.
	{Place: "README.md", Text: "ghcr.io/barancezayirli/dsforms:", Until: "T12", Reason: "the only image there is"},
	{Place: "README.md", Text: "badge/ghcr.io-dsforms", Until: "T12", Reason: "the only image there is"},
	{Place: "README.md", Text: "pkgs/container/dsforms", Until: "T12", Reason: "the only image there is"},
	{Place: "docs/deployment.md", Text: "ghcr.io/barancezayirli/dsforms:", Until: "T12", Reason: "the only image there is"},
	{Place: "docs/index.html", Text: "ghcr.io/barancezayirli/dsforms:", Until: "T12", Reason: "the only image there is"},

	// For now: what a browser holds.
	{Place: "internal/auth/auth.go", Text: `"dsforms_session"`, Until: "T5", Reason: "the new cookie signs everyone out once, with the new sign-in page (GRD-D5)"},
	{Place: "internal/flash/flash.go", Text: `"dsforms_flash"`, Until: "T5", Reason: "changes with the other cookie"},
	{Place: "static/app.js", Text: `'dsforms.rail'`, Until: "T5", Reason: "a browser holds the menu's setting under this name"},
	{Place: "templates/base.html", Text: `'dsforms.rail'`, Until: "T5", Reason: "a browser holds the menu's setting under this name"},
}
