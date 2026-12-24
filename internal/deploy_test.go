package internal_test

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Mohith-c7/quittance/internal/testutil"
)

// These tests check the container files without a Docker engine. The running stack is tested by
// .github/workflows/container.yml.

const (
	superuserPassword = "QUITTANCE_DB_SUPERUSER_PASSWORD"
	ownerPassword     = "QUITTANCE_DB_OWNER_PASSWORD"
	appPassword       = "QUITTANCE_DB_APP_PASSWORD"
	masterKey         = "QUITTANCE_MASTER_KEY"
)

var deploySecrets = []string{superuserPassword, ownerPassword, appPassword, masterKey}

func readFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// envWithout returns the environment without the variables whose names have one of the prefixes.
func envWithout(prefixes ...string) []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(kv, p) })
	})
}

type composeService struct {
	Image       string            `json:"image"`
	User        string            `json:"user"`
	ReadOnly    bool              `json:"read_only"`
	CapDrop     []string          `json:"cap_drop"`
	SecurityOpt []string          `json:"security_opt"`
	Privileged  bool              `json:"privileged"`
	Restart     string            `json:"restart"`
	Command     []string          `json:"command"`
	Environment map[string]string `json:"environment"`
	Networks    map[string]any    `json:"networks"`
	Ports       []struct {
		HostIP    string `json:"host_ip"`
		Published string `json:"published"`
	} `json:"ports"`
	DependsOn map[string]struct {
		Condition string `json:"condition"`
	} `json:"depends_on"`
}

// loadCompose returns the file as Compose itself resolves it, with a recognisable value for each secret.
func loadCompose(t *testing.T) (services map[string]composeService, internalNetworks map[string]bool) {
	t.Helper()
	var file struct {
		Services map[string]composeService `json:"services"`
		Networks map[string]struct {
			Internal bool `json:"internal"`
		} `json:"networks"`
	}
	if err := json.Unmarshal(composeConfig(t, ""), &file); err != nil {
		t.Fatal(err)
	}
	internalNetworks = map[string]bool{}
	for name, n := range file.Networks {
		internalNetworks[name] = n.Internal
	}
	return file.Services, internalNetworks
}

// composeConfig returns the output of `docker compose config` with the secrets and more lines in the .env file.
func composeConfig(t *testing.T, settings string) []byte {
	t.Helper()
	needCompose(t)
	envFile := filepath.Join(t.TempDir(), "env")
	var values strings.Builder
	for _, name := range deploySecrets {
		values.WriteString(name + "=canary-" + name + "\n")
	}
	values.WriteString(settings)
	if err := os.WriteFile(envFile, []byte(values.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("docker", "compose", "--env-file", envFile, "--file", "../deploy/compose.yaml", "config", "--format", "json")
	cmd.Env = envWithout("QUITTANCE_", "COMPOSE_")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose config: %v", err)
	}
	return out
}

func needCompose(t *testing.T) {
	t.Helper()
	if err := exec.Command("docker", "compose", "version").Run(); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("docker compose: %v", err)
		}
		t.Skipf("needs the docker command with its compose plugin: %v", err)
	}
}

// The guide promises that COMPOSE_PROJECT_NAME separates two installations on one machine.
func TestComposeProjectNameSeparatesInstallations(t *testing.T) {
	for project, settings := range map[string]string{
		"quittance":         "",
		"quittance-staging": "COMPOSE_PROJECT_NAME=quittance-staging\n",
	} {
		type named struct {
			Name     string `json:"name"`
			External bool   `json:"external"`
		}
		var file struct {
			Name     string `json:"name"`
			Services map[string]struct {
				ContainerName string `json:"container_name"`
			} `json:"services"`
			Networks map[string]named `json:"networks"`
			Volumes  map[string]named `json:"volumes"`
		}
		if err := json.Unmarshal(composeConfig(t, settings), &file); err != nil {
			t.Fatal(err)
		}
		if file.Name != project || len(file.Networks) == 0 || len(file.Volumes) == 0 {
			t.Errorf("name = %q, want %q; networks = %v, volumes = %v", file.Name, project, file.Networks, file.Volumes)
		}
		for service, s := range file.Services {
			if s.ContainerName != "" {
				t.Errorf("%s: the container name %q is the same in every project", service, s.ContainerName)
			}
		}
		for _, group := range []map[string]named{file.Networks, file.Volumes} {
			for key, n := range group {
				if n.Name != project+"_"+key || n.External {
					t.Errorf("%s of project %s is named %q, external = %v", key, project, n.Name, n.External)
				}
			}
		}
	}
}

func TestComposeGivesEachServiceOnlyItsCredentials(t *testing.T) {
	services, _ := loadCompose(t)
	want := map[string][]string{
		"database":      {superuserPassword},
		"bootstrap":     {superuserPassword, ownerPassword, appPassword},
		"migrate":       {ownerPassword},
		"server":        {appPassword, masterKey},
		"server-health": nil,
	}
	if got := slices.Sorted(maps.Keys(services)); !slices.Equal(got, slices.Sorted(maps.Keys(want))) {
		t.Errorf("services = %q", got)
	}
	for name, s := range services {
		for _, secret := range deploySecrets {
			has := false
			for _, v := range s.Environment {
				has = has || strings.Contains(v, "canary-"+secret)
			}
			if has != slices.Contains(want[name], secret) {
				t.Errorf("%s: has %s = %v", name, secret, has)
			}
		}
	}
	for service, prefix := range map[string]string{
		"migrate": "postgres://quittance_owner:", "server": "postgres://quittance_app:",
	} {
		variable := map[string]string{"migrate": "QUITTANCE_MIGRATE_DATABASE_URL", "server": "QUITTANCE_DATABASE_URL"}[service]
		if url := services[service].Environment[variable]; !strings.HasPrefix(url, prefix) {
			t.Errorf("%s: %s does not use the role in %s", service, variable, prefix)
		}
	}
}

// A vantage point runs on a machine that is less trusted than the server, so it gets nothing of the server's.
func TestComposeFileOfAVantagePoint(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "env")
	content := "QUITTANCE_VANTAGE_SERVER_URL=https://quittance.example.com\nQUITTANCE_VANTAGE_ENROLMENT_TOKEN=canary-token\n"
	for _, name := range deploySecrets {
		content += name + "=canary-" + name + "\n"
	}
	if err := os.WriteFile(envFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	needCompose(t)
	cmd := exec.Command("docker", "compose", "--env-file", envFile, "--file", "../deploy/compose.vantage.yaml", "config", "--format", "json")
	cmd.Env = envWithout("QUITTANCE_", "COMPOSE_")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose config: %v", err)
	}
	for _, name := range deploySecrets {
		if strings.Contains(string(out), "canary-"+name) {
			t.Errorf("a vantage point gets %s", name)
		}
	}
	var file struct {
		Name     string `json:"name"`
		Services map[string]struct {
			composeService
			Volumes []struct{ Type, Source, Target string } `json:"volumes"`
		} `json:"services"`
	}
	if err := json.Unmarshal(out, &file); err != nil {
		t.Fatal(err)
	}
	s, ok := file.Services["vantage"]
	if !ok || len(file.Services) != 1 || file.Name == "quittance" {
		t.Fatalf("project %s has the services %v", file.Name, slices.Collect(maps.Keys(file.Services)))
	}
	if !s.ReadOnly || !slices.Equal(s.CapDrop, []string{"ALL"}) || !slices.Contains(s.SecurityOpt, "no-new-privileges:true") || s.Privileged || len(s.Ports) != 0 ||
		s.Restart != "unless-stopped" || !slices.Equal(s.Command, []string{"vantage"}) || s.Image != "quittance:local" {
		t.Errorf("service = %+v", s)
	}
	if len(s.Volumes) != 1 || s.Volumes[0].Type != "volume" || !strings.HasPrefix(s.Environment["QUITTANCE_VANTAGE_STATE_FILE"], s.Volumes[0].Target+"/") {
		t.Errorf("volumes = %v, state file %s", s.Volumes, s.Environment["QUITTANCE_VANTAGE_STATE_FILE"])
	}
	// The image has that directory, or the volume would belong to root.
	if !strings.Contains(readFile(t, "../Dockerfile"), "/out/state"+s.Volumes[0].Target+" &&") {
		t.Error("the image has no directory for the state")
	}
	if s.Environment["QUITTANCE_DNS_RESOLVERS"] == "" || s.Environment["QUITTANCE_VANTAGE_ENROLMENT_TOKEN"] != "canary-token" {
		t.Errorf("environment = %v", s.Environment)
	}
}

// serverSettings are the variables of the server that deploy/.env can set, with a valid value for each.
var serverSettings = map[string]string{
	"QUITTANCE_LOG_LEVEL":                "warn",
	"QUITTANCE_SETUP_TOKEN":              "canary-setup-token-0123456789abcdefgh",
	"QUITTANCE_TRUSTED_PROXIES":          "172.18.0.1,10.0.0.0/8",
	"QUITTANCE_SESSION_IDLE_TIMEOUT":     "10m",
	"QUITTANCE_SESSION_ABSOLUTE_TIMEOUT": "8h",
}

func TestComposePassesTheSettingsOfTheServer(t *testing.T) {
	var settings strings.Builder
	for name, value := range serverSettings {
		settings.WriteString(name + "=" + value + "\n")
	}
	var file struct {
		Services map[string]composeService `json:"services"`
	}
	if err := json.Unmarshal(composeConfig(t, settings.String()), &file); err != nil {
		t.Fatal(err)
	}
	defaults, _ := loadCompose(t)
	for name, value := range serverSettings {
		if got := file.Services["server"].Environment[name]; got != value {
			t.Errorf("%s = %q reaches the server as %q", name, value, got)
		}
		// Empty lets the server use its own default.
		if got, passed := defaults["server"].Environment[name]; !passed || (got != "" && name != "QUITTANCE_LOG_LEVEL") {
			t.Errorf("%s: without a setting the server gets %q", name, got)
		}
	}
	for name, s := range file.Services {
		if _, has := s.Environment["QUITTANCE_SETUP_TOKEN"]; has != (name == "server") {
			t.Errorf("%s: has the setup token = %v", name, has)
		}
	}
}

// Nobody looks for a setting in compose.yaml, and the server's own documentation must know it too.
func TestDeployEnvExampleDocumentsEverySetting(t *testing.T) {
	documented := func(file string) map[string]bool {
		names := map[string]bool{}
		for _, m := range regexp.MustCompile(`(?m)^(?:# )?([A-Z_]+)=`).FindAllStringSubmatch(readFile(t, file), -1) {
			names[m[1]] = true
		}
		return names
	}
	used := map[string]bool{"COMPOSE_PROJECT_NAME": true} // Compose itself reads this one.
	for _, m := range regexp.MustCompile(`\$\{([A-Z_]+)`).FindAllStringSubmatch(readFile(t, "../deploy/compose.yaml"), -1) {
		used[m[1]] = true
	}
	if got := documented("../deploy/.env.example"); !maps.Equal(got, used) {
		t.Errorf("deploy/.env.example has %q, compose.yaml uses %q", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(used)))
	}
	server := documented("../.env.example")
	for name := range serverSettings {
		if !server[name] {
			t.Errorf(".env.example does not document %s", name)
		}
	}
}

// An operator copies these commands, so they must be the ones that the workflow proves.
func TestGuideGivesTheCommandsThatTheWorkflowRuns(t *testing.T) {
	const (
		guide, runbook   = "../docs/deployment/self-hosting.md", "../docs/operations/runbook.md"
		example          = "../deploy/.env.example"
		workflow, script = "../.github/workflows/container.yml", "../scripts/stack-journey.sh"
	)
	for _, tt := range []struct {
		command string
		files   []string
	}{
		{"docker network inspect quittance_web --format '{{(index .IPAM.Config 0).Gateway}}'", []string{guide, example, workflow}},
		{"server /quittance reset-password ", []string{guide, runbook, script}},
		{"--no-log-prefix server | ", []string{guide, script}},
	} {
		for _, file := range tt.files {
			if !strings.Contains(readFile(t, file), tt.command) {
				t.Errorf("%s does not contain %q", file, tt.command)
			}
		}
	}
	for name := range serverSettings {
		if !strings.Contains(readFile(t, guide), "\n| `"+name+"` |") {
			t.Errorf("%s has no row for %s", guide, name)
		}
	}
}

func TestComposeExposesOnlyTheServerOnLoopback(t *testing.T) {
	services, internalNetworks := loadCompose(t)
	for name, s := range services {
		if (len(s.Ports) > 0) != (name == "server") {
			t.Errorf("%s: ports = %v", name, s.Ports)
		}
		for _, p := range s.Ports {
			if p.HostIP != "127.0.0.1" {
				t.Errorf("%s: port %s is published on %q", name, p.Published, p.HostIP)
			}
		}
	}
	for network := range services["database"].Networks {
		if !internalNetworks[network] {
			t.Errorf("the database is on network %s, which is not internal", network)
		}
	}
	if len(services["database"].Networks) == 0 {
		t.Error("the database is on no named network")
	}
}

func TestComposeRestrictsContainersAndOrdersTheStart(t *testing.T) {
	services, _ := loadCompose(t)
	for name, s := range services {
		if s.Privileged || !slices.Contains(s.SecurityOpt, "no-new-privileges:true") {
			t.Errorf("%s: privileged = %v, security_opt = %q", name, s.Privileged, s.SecurityOpt)
		}
		// The entry point of the PostgreSQL image starts as root and changes the owner of its files.
		if name != "database" && (!s.ReadOnly || !slices.Equal(s.CapDrop, []string{"ALL"})) {
			t.Errorf("%s: read_only = %v, cap_drop = %q", name, s.ReadOnly, s.CapDrop)
		}
		wantRestart := "unless-stopped"
		if name == "bootstrap" || name == "migrate" {
			wantRestart = "no"
		}
		if s.Restart != wantRestart {
			t.Errorf("%s: restart = %q, want %q", name, s.Restart, wantRestart)
		}
	}
	for _, step := range []struct{ service, after, condition string }{
		{"bootstrap", "database", "service_healthy"},
		{"migrate", "bootstrap", "service_completed_successfully"},
		{"server", "migrate", "service_completed_successfully"},
	} {
		if got := services[step.service].DependsOn[step.after].Condition; got != step.condition {
			t.Errorf("%s waits for %s with condition %q, want %q", step.service, step.after, got, step.condition)
		}
	}
	if got := services["server"].Environment[masterKey]; got != "canary-"+masterKey {
		t.Errorf("the server gets the master key %q", got)
	}
	if got := services["migrate"].Command; !slices.Equal(got, []string{"migrate"}) {
		t.Errorf("migrate runs %q", got)
	}
}

func TestDeploymentImagesArePinned(t *testing.T) {
	services, _ := loadCompose(t)
	digest := regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
	for name, s := range services {
		if s.Image != "quittance:local" && !digest.MatchString(s.Image) {
			t.Errorf("%s: image %q has no digest", name, s.Image)
		}
	}
	for _, m := range regexp.MustCompile(`(?mi)^\s*FROM\s+(?:--\S+\s+)*(\S+)`).FindAllStringSubmatch(readFile(t, "../Dockerfile"), -1) {
		if m[1] != "scratch" && !digest.MatchString(m[1]) {
			t.Errorf("Dockerfile: image %q has no digest", m[1])
		}
	}
}

func TestDockerfileFinalStage(t *testing.T) {
	dockerfile := readFile(t, "../Dockerfile")
	stages := regexp.MustCompile(`(?m)^FROM `).Split(dockerfile, -1)
	final := stages[len(stages)-1]
	if !strings.HasPrefix(final, "scratch\n") {
		t.Errorf("the final stage starts from %q", strings.SplitN(final, "\n", 2)[0])
	}
	if user := regexp.MustCompile(`(?m)^USER (.*)$`).FindStringSubmatch(final); user == nil || !regexp.MustCompile(`^[1-9]\d*:[1-9]\d*$`).MatchString(user[1]) {
		t.Errorf("USER = %q, want a numeric user and group other than 0", user)
	}
	copies := regexp.MustCompile(`(?m)^(?:COPY|ADD) .* (\S+)$`).FindAllStringSubmatch(final, -1)
	var targets []string
	for _, c := range copies {
		targets = append(targets, c[1])
	}
	// The last one is an empty directory for the state of a vantage point.
	if want := []string{"/etc/ssl/certs/ca-certificates.crt", "/quittance", "/"}; !slices.Equal(targets, want) {
		t.Errorf("the image receives %q, want %q", targets, want)
	}
	if regexp.MustCompile(`go build[^\n]*-tags`).MatchString(dockerfile) {
		t.Error("the binary is built with a build tag; `dev` must never reach the image")
	}
}

func TestDeployEnvExampleHasNoSecrets(t *testing.T) {
	example := readFile(t, "../deploy/.env.example")
	for _, name := range deploySecrets {
		if !regexp.MustCompile(`(?m)^` + name + `=$`).MatchString(example) {
			t.Errorf("%s is missing or has a value", name)
		}
	}
}

func TestContainerWorkflowCannotPublish(t *testing.T) {
	workflow := readFile(t, "../.github/workflows/container.yml")
	if got := regexp.MustCompile(`(?m)^ *permissions:[^\n]*(?:\n +[a-z-]+: \w+)*`).FindAllString(workflow, -1); !slices.Equal(got, []string{"permissions:\n  contents: read"}) {
		t.Errorf("permissions = %q", got)
	}
	uses := regexp.MustCompile(`(?m)\buses: *(\S+)`).FindAllStringSubmatch(workflow, -1)
	if len(uses) == 0 {
		t.Error("no action found")
	}
	for _, u := range uses {
		if !regexp.MustCompile(`@[0-9a-f]{40}$`).MatchString(u[1]) {
			t.Errorf("action %s is not pinned to a commit", u[1])
		}
	}
	if m := regexp.MustCompile(`docker (?:compose |image |buildx )?(?:push|login)|--push|secrets\.|pull_request_target`).FindString(workflow); m != "" {
		t.Errorf("the workflow contains %q", m)
	}
}

// workflowStep returns the script of a step of the container workflow.
func workflowStep(t *testing.T, name string) string {
	t.Helper()
	_, rest, ok := strings.Cut(readFile(t, "../.github/workflows/container.yml"), "- name: "+name+"\n        run: |\n")
	if !ok {
		t.Fatalf("no step %q with a script", name)
	}
	var script strings.Builder
	for line := range strings.Lines(rest) {
		body, indented := strings.CutPrefix(line, "          ")
		if !indented && strings.TrimSpace(line) != "" {
			break
		}
		script.WriteString(body)
	}
	return script.String()
}

// Docker Compose 2.38.2, which the ubuntu-24.04 runner has, uses compose-go 2.7.1. That version visits the file
// in the random order of Go maps and reports only the first missing variable. The step must accept any of them.
func TestWorkflowStepAcceptsAnyMissingSecret(t *testing.T) {
	step := workflowStep(t, "The stack does not start without its secrets")
	run := func(t *testing.T, fake string) ([]byte, error) {
		cmd := exec.Command(testutil.BashPath(t), "-eo", "pipefail", "-c", step)
		cmd.Dir = t.TempDir()
		cmd.Env = append(envWithout("QUITTANCE_", "PATH=", "Path="), testutil.FakeProgram(t, "docker", fake))
		return cmd.CombinedOutput()
	}
	for i, first := range deploySecrets {
		t.Run(first, func(t *testing.T) {
			order := strings.Join(slices.Concat(deploySecrets[i:], deploySecrets[:i]), " ")
			out, err := run(t, `if [ -f .env ]; then . ./.env; fi
for name in `+order+`; do
  eval "value=\${$name:-}"
  if [ -z "$value" ]; then
    echo "error while interpolating services.x: required variable $name is missing a value: set it in deploy/.env, see deploy/.env.example" >&2
    exit 1
  fi
done
`)
			if err != nil {
				t.Errorf("the step fails when Compose names %s first: %v\n%s", first, err, out)
			}
		})
	}
	t.Run("stack starts", func(t *testing.T) {
		if out, err := run(t, "exit 0\n"); err == nil {
			t.Errorf("the step passes although the stack started\n%s", out)
		}
	})
	t.Run("other failure", func(t *testing.T) {
		if out, err := run(t, "echo 'Cannot connect to the Docker daemon' >&2; exit 1\n"); err == nil {
			t.Errorf("the step passes although Compose failed for another reason\n%s", out)
		}
	})
}

// runWorkflowStep runs a step of the container workflow with a shell script in the place of docker. Requests to
// the server succeed. The script of the journey prints $BEFORE, or $AFTER once a trusted proxy is configured.
func runWorkflowStep(t *testing.T, name, docker string, env ...string) (string, error) {
	t.Helper()
	const fakes = `curl() { :; }
bash() { if grep -qs TRUSTED_PROXIES= .env; then echo "${AFTER}"; else echo "${BEFORE}"; fi; }
`
	cmd := exec.Command(testutil.BashPath(t), "-eo", "pipefail", "-c", fakes+workflowStep(t, name))
	cmd.Dir = t.TempDir()
	cmd.Env = append(envWithout("QUITTANCE_", "PATH=", "Path="), testutil.FakeProgram(t, "docker", docker),
		"RUNNER_TEMP=.", "IMAGE=quittance:local", "BASE_URL=http://server.invalid")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestWorkflowStepChecksTheFilesOfTheImage(t *testing.T) {
	const (
		bundle      = "etc/ssl/certs/ca-certificates.crt"
		certificate = "-----BEGIN CERTIFICATE-----\nx\n-----END CERTIFICATE-----\n"
	)
	// What Docker adds to a container of any image (daemon/initlayer in github.com/moby/moby).
	added := []string{".dockerenv", "dev/console", "etc/hostname", "etc/hosts", "etc/mtab", "etc/resolv.conf"}
	for _, tt := range []struct {
		name    string
		files   map[string]string
		devCode string
		ok      bool
	}{
		{"as intended", map[string]string{"quittance": "x", bundle: certificate}, "2", true},
		{"another file", map[string]string{"quittance": "x", bundle: certificate, "etc/passwd": "x"}, "2", false},
		{"no binary", map[string]string{bundle: certificate}, "2", false},
		{"no certificates", map[string]string{"quittance": "x"}, "2", false},
		{"empty bundle", map[string]string{"quittance": "x", bundle: ""}, "2", false},
		{"built with the dev tag", map[string]string{"quittance": "x", bundle: certificate}, "1", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			write := func(name, content string) {
				path := filepath.Join(root, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range added {
				write(name, "")
			}
			for name, content := range tt.files {
				write(name, content)
			}
			out, err := runWorkflowStep(t, "The image contains only the production binary and CA certificates", `case "$1" in
create) echo container ;;
export) (cd "${ROOT}" && tar -cf - $(ls -A)) > "$3" ;;
rm) ;;
run) exit "${DEV_CODE}" ;;
*) echo "unexpected: docker $*" >&2; exit 99 ;;
esac
`, "ROOT="+root, "DEV_CODE="+tt.devCode)
			if (err == nil) != tt.ok || strings.Contains(out, "unexpected") {
				t.Errorf("err = %v, want success = %v\n%s", err, tt.ok, out)
			}
		})
	}
}

// If the restore brought nothing back, the migrations would create the tables again and the server would be ready.
func TestWorkflowStepNoticesAnEmptyRestore(t *testing.T) {
	// Remembers in files whether the extra table is in the database and in the dump.
	const docker = `case "$*" in
*pg_dump*) if [ -f in-database ]; then echo table; fi ;;
*pg_restore*) if [ "${RESTORES}" = yes ] && grep -q table; then touch in-database; fi ;;
*"create table"*) touch in-database ;;
*"rename to"*) rm in-database ;;
*"select value"*) if [ -f in-database ]; then echo kept; else echo "relation does not exist" >&2; exit 1; fi ;;
esac
`
	for restores, ok := range map[string]bool{"yes": true, "no": false} {
		out, err := runWorkflowStep(t, "Back up and restore", docker, "RESTORES="+restores)
		if (err == nil) != ok {
			t.Errorf("restore works = %s: err = %v\n%s", restores, err, out)
		}
	}
}

// The order matters: only a restart after the setup shows that data survives, and only a restore after it that a
// backup contains the accounts.
func TestContainerWorkflowUsesTheInstallation(t *testing.T) {
	workflow := readFile(t, "../.github/workflows/container.yml")
	position := 0
	for _, want := range []string{
		"docker compose up --detach",
		"stack-journey.sh first-run",
		"stack-journey.sh client-address 203.0.113.7",
		"docker compose restart database server\n",
		"stack-journey.sh again",
		"docker compose down\n",
		"docker compose up --detach",
		"stack-journey.sh again",
		"stack-journey.sh reset-password",
		"pg_dump",
		"pg_restore",
		"stack-journey.sh again",
	} {
		i := strings.Index(workflow[position:], want)
		if i < 0 {
			t.Fatalf("the workflow does not run %q after\n%s", want, workflow[:position])
		}
		position += i + len(want)
	}
}

func TestWorkflowStepComparesTheClientAddress(t *testing.T) {
	const docker = `case "$1" in network) echo 172.18.0.1 ;; esac
`
	for _, tt := range []struct {
		name, before, after string
		ok                  bool
	}{
		{"as documented", "172.18.0.1", "203.0.113.7", true},
		{"header believed from anyone", "203.0.113.7", "203.0.113.7", false},
		{"header never believed", "172.18.0.1", "172.18.0.1", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// "bash" stands for the script of the journey, which TestStackJourney in cmd/quittance tests.
			out, err := runWorkflowStep(t, "The server believes X-Forwarded-For from the configured proxy only",
				docker, "BEFORE="+tt.before, "AFTER="+tt.after)
			if (err == nil) != tt.ok {
				t.Errorf("err = %v, want success = %v\n%s", err, tt.ok, out)
			}
		})
	}
}

// The lint script reads these files, so a change to one of them must start the workflow that runs it.
func TestContainerWorkflowRunsWhenLintedFilesChange(t *testing.T) {
	_, paths, _ := strings.Cut(readFile(t, "../.github/workflows/container.yml"), "paths: &paths\n")
	paths, _, _ = strings.Cut(paths, "  push:\n")
	for _, path := range []string{
		"Dockerfile", ".dockerignore", "deploy/**", "internal/**", "go.mod",
		"scripts/lint-deploy.sh", "scripts/env.sh", "scripts/stack-journey.sh", ".github/workflows/**",
	} {
		if !strings.Contains(paths, "      - "+path+"\n") {
			t.Errorf("a change to %s does not start the workflow", path)
		}
	}
}

// A dump contains the data of every organisation and must not end up in a commit.
func TestDatabaseDumpsStayOutOfGit(t *testing.T) {
	cmd := exec.Command("git", "check-ignore", "--quiet", "deploy/quittance-20261224T120000Z.dump")
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("Git does not ignore a dump in deploy: %v %s", err, out)
	}
	redirects := regexp.MustCompile(`(?m)[<>] *(\S+).*\.dump"?$`).FindAllStringSubmatch(readFile(t, "../docs/deployment/self-hosting.md"), -1)
	if len(redirects) != 3 {
		t.Errorf("found %d commands that write or read a dump, want 3: %q", len(redirects), redirects)
	}
	for _, r := range redirects {
		if !strings.HasPrefix(r[1], "~/quittance-backups/") {
			t.Errorf("the guide keeps a dump at %q, which can be inside the clone", r[1])
		}
	}
}

func TestBootstrapValidatesPasswordsBeforeConnecting(t *testing.T) {
	for _, tt := range []struct {
		name, superuser, owner, app, want string
		connects                          bool
	}{
		{name: "valid", owner: "Az09._~-", app: "b", connects: true, want: "roles and database are ready"},
		{name: "three values", superuser: "canary", owner: "Az09._~-", app: "b", connects: true, want: "roles and database are ready"},
		{name: "superuser and owner", superuser: "canary", owner: "canary", app: "b", want: "superuser must not have the same password"},
		{name: "superuser and runtime", superuser: "canary", owner: "a", app: "canary", want: "superuser must not have the same password"},
		{name: "owner empty", app: "canary", want: "OWNER_PASSWORD is empty"},
		{name: "runtime empty", owner: "canary", want: "APP_PASSWORD is empty"},
		{name: "same", owner: "canary", app: "canary", want: "must not have the same password"},
		{name: "breaks the URL", owner: "canary@host", app: "b", want: "OWNER_PASSWORD"},
		{name: "percent", owner: "canary%41", app: "b", want: "OWNER_PASSWORD"},
		{name: "quote", owner: "a", app: "canary'; drop role x; --", want: "APP_PASSWORD"},
		{name: "space", owner: "a", app: "canary b", want: "APP_PASSWORD"},
		{name: "second line", owner: "a", app: "b\ncanary!", want: "APP_PASSWORD"},
		{name: "trailing newline", owner: "a", app: "canary\n", want: "APP_PASSWORD"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := exec.Command(testutil.BashPath(t), "../deploy/bootstrap-roles.sh")
			cmd.Env = append(envWithout("PATH=", "Path=", "PGPASSWORD=", "OWNER_PASSWORD=", "APP_PASSWORD="),
				testutil.FakeProgram(t, "psql", "echo connected \"$@\"\ncat > /dev/null\n"),
				"PGPASSWORD="+tt.superuser, "OWNER_PASSWORD="+tt.owner, "APP_PASSWORD="+tt.app)
			b, err := cmd.CombinedOutput()
			out := string(b)
			if (err == nil) != tt.connects || strings.Contains(out, "connected") != tt.connects || !strings.Contains(out, tt.want) {
				t.Errorf("err = %v, output = %q, want %q and connects = %v", err, out, tt.want, tt.connects)
			}
			// Neither messages nor arguments, which other users of the machine can see, may contain a password.
			if strings.Contains(out, "canary") || strings.Contains(out, tt.owner) && tt.connects {
				t.Errorf("the output shows a password: %q", out)
			}
		})
	}
}

func TestBootstrapReportsFailureOfPsql(t *testing.T) {
	cmd := exec.Command(testutil.BashPath(t), "../deploy/bootstrap-roles.sh")
	cmd.Env = append(envWithout("PATH=", "Path="), testutil.FakeProgram(t, "psql", "exit 3\n"), "OWNER_PASSWORD=a", "APP_PASSWORD=b")
	if out, err := cmd.CombinedOutput(); err == nil || strings.Contains(string(out), "ready") {
		t.Errorf("err = %v, output = %q; a failed psql must stop the start of the stack", err, out)
	}
}
