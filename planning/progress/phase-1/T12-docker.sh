#!/bin/bash
# T12 with Docker: the upgrade guide, followed on real installs, forwards and back (GRD-AC15, GRD-R9). What it types is
# taken out of the guide, the README and the deployment page, so a wrong line there fails here.
#
#   planning/progress/phase-1/T12-docker.sh [<commit> [<guide>]]
#       the new version, HEAD when not given; it must be committed. The guide is that commit's docs/upgrading.md
#
# The reader is the one of upgrading_steps_test.go: that test follows the guide with containers that are only names, and
# writes down each line it typed. Here the same lines meet real containers, and Docker has to answer as the test expected.
# One container is started in each way an owner may have: the README's, --rm with no place for the data, a folder, and a
# container and a volume with other names, 127.0.0.1 in front of the port and --restart always. Then every line of both
# ways back has an error once. Then Compose with the image and with the source, also with an error at each line, and with
# the old docker-compose. The lead runs this before the merge, and again for the QA round.
#
# Nothing is pushed or published. The new image is built here, and gets both names under "t12-check-<pid>/" instead of
# ghcr.io/barancezayirli/. "docker pull" and "git pull" of the guide are answered here: they bring the new version.
# The rest runs as it is written, with names, volume and port of this script's own; it removes them at its end, also
# when it fails. Needs docker with Compose 2.24, go, curl, python3, the tags v1.1.0 and v1.3.0, and the network the first
# time, for the published images of 1.1.0 and of the old docker-compose. A few minutes once the images are there.
# Exit: 0 every check passed, 1 one failed, 2 it could not run.
set -u
me="t12-check-$$" port=18097 new=${1:-HEAD} guide=${2:-}
[ -z "$guide" ] || guide=$(cd "$(dirname "$guide")" && pwd)/$(basename "$guide")
. "$(dirname "$0")/docker-parts.sh"
needs v1.1.0 v1.3.0
published=ghcr.io/barancezayirli/dsforms:1.1.0 old_compose=docker/compose:1.29.2
for image in "$published" "$old_compose"; do
  docker image inspect "$image" > /dev/null 2>&1 && continue
  docker pull -q "$image" > /dev/null || stop "could not get $image"
  [ "$image" = "$published" ] || images="$images $image"
done

# page writes a page of a commit to the temporary folder, and prints where it is.
page() { git -C "$root" show "$1:$2" > "$work/$1-$(basename "$2")" || stop "$1 has no $2"; echo "$work/$1-$(basename "$2")"; }
[ -n "$guide" ] || guide=$(page "$new" docs/upgrading.md) || exit 2

# blocks prints the blocks of a page in one language that match a pattern, in the section whose heading matches one, but
# none that match the pattern after that.
blocks() {
  python3 -I - "$@" << 'PY'
import re, sys
file, language, section, wanted = sys.argv[1:5]
without = sys.argv[5] if len(sys.argv) > 5 else r"(?!)"
depth, inside, found, block = 0, section == "", [], None
for line in open(file, encoding="utf-8"):
    if block is not None:
        if line.startswith("```"):
            text = "".join(block)
            if inside and re.search(wanted, text, re.M) and not re.search(without, text, re.M):
                found.append(text)
            block = None
        else:
            block.append(line)
    elif line.startswith("```"):
        block = [] if line.strip() == "```" + language else ["\0"]
    elif section and (title := re.match(r"(#{2,6}) +(.*)", line)):
        level = len(title[1])
        if inside and level <= depth:
            inside, section = False, r"(?!)"
        elif not inside and re.search(section, title[2], re.I):
            inside, depth = True, level
found = [b for b in found if "\0" not in b]
if not found:
    sys.exit(f"no {language} block like {wanted!r} below a heading like {sys.argv[3]!r} in {file}")
print("\n".join(found))
PY
}

# The commands the guide's lines meet instead of the real ones.
mkdir "$work/bin"
docker=$(command -v docker) git=$(command -v git)
own=dsforms # the name of the owner's container, in the guide's words
export me port new root work docker git own old_compose
export -f stop source_of
cat > "$work/bin/docker" << 'SH'
#!/bin/bash
# The words of the guide, in the names of this check. A pull brings the new version under both names.
words=()
for word in "$@"; do
  case "$word" in ghcr.io/barancezayirli/*) word="$me/${word#ghcr.io/barancezayirli/}" ;; esac
  if [ "$1" != compose ]; then
    case "$word" in
      dsforms | dsforms:/* | dsforms-[a-z]* | "$own" | *_data:/*) word="$me-$word" ;; # never the reader's own
    esac
  fi
  words+=("$word")
done
case "$1 ${2:-}" in
  "pull "* | "compose pull") released && exit 0; exit 1 ;;
  "run "* | "create "*) exec "$docker" "$1" --pull=never "${words[@]:1}" ;;
esac
exec "$docker" "${words[@]}"
SH
cat > "$work/bin/released" << 'SH'
#!/bin/bash
for name in formward dsforms; do "$docker" tag "$me/new" "$me/$name:latest" || exit 1; done
SH
cat > "$work/bin/docker-compose" << 'SH'
#!/bin/bash
# The old one, 1.29.2. It has no terminal here.
[ "$1" != pull ] || exec released
[ "$1" != exec ] || set -- exec -T "${@:2}"
exec "$docker" run --rm --platform linux/amd64 --name "$me-old-compose" -v /var/run/docker.sock:/var/run/docker.sock \
  -v "$PWD:$PWD" -w "$PWD" -e COMPOSE_PROJECT_NAME="$me" "$old_compose" "$@"
SH
cat > "$work/bin/git" << 'SH'
#!/bin/bash
# The source of the version that is asked for.
case "$1 $2" in
  "pull "*) source_of "$new" ;;
  "checkout main") ;; # the pull after it brings the new version
  "checkout "*) source_of "$2" ;;
  "-C "*) exec "$git" "$@" ;; # source_of asks the real one
  *) echo "git $1 is not expected here" >&2; exit 1 ;;
esac
SH
chmod +x "$work"/bin/*

# typed runs lines in the install's folder as its owner would, and keeps what they answered.
typed() { (cd "$install" && PATH="$work/bin:$PATH" bash -euc "$1") > "$work/typed.log" 2>&1 < /dev/null; }
# called: the running version calls itself this on its sign-in page.
called() { is "$(curl -s "$site/admin/login" | tr '[:upper:]' '[:lower:]' | grep -oE 'formward|dsforms' | sort -u)" "$1"; }
# starts_with_messages makes a form in the earlier version, with two messages.
starts_with_messages() {
  serving || exit 1
  check "the earlier version runs" called dsforms
  check "the earlier version: signs in" signs_in admin admin
  makes_a_form
  check "the earlier version: takes a message" stored "written before"
  check "the earlier version: takes its last message" stored "just before the upgrade"
  newest="just before the upgrade" written=0
}
ours() { docker ps "$@" --filter "name=^$me[-_]" --format '{{.Names}}'; }
# copies types the copy of the guide twice: for whoever begins again, the second one has to be there too.
copies() {
  local lines time file
  lines=$(blocks "$guide" bash '\bcopy\b' "$1") || { bad "GRD-R9 the guide has a copy like $1"; exit 1; }
  [ -z "${2:-}" ] || lines=${lines//docker compose/docker-compose}
  printf '%s\n' "$lines" | sed 's/^/      $ /'
  for time in first second; do
    typed "$lines" || { cat "$work/typed.log"; bad "GRD-R9 the copy, the $time time"; exit 1; }
    file=$(sed -n 's|.*Backup created: .*/\(dsforms-backup-[^/ ]*\.db\).*|\1|p' "$work/typed.log" | tr -d '\r')
    check "GRD-R9 the $time copy: the folder has the file that was named, with every message" \
      is "$(messages "$install/formward-copy/$file")" "$(printf 'just before the upgrade\nwritten before')"
  done
}
# no_copies clears the folder for the next install.
no_copies() { find "$install" -mindepth 1 -maxdepth 1 ! -name data -exec rm -rf {} +; }
data_files() { docker exec "$1" ls /data | grep '\.db$'; }
# earlier gives the old name the image it had before the release.
earlier() {
  docker image rm "$me/formward:latest" > /dev/null 2>&1
  docker tag "$published" "$me/dsforms:latest" && docker tag "$published" "$me/dsforms:1.1.0" || stop "no image of 1.1.0"
}

echo "== the new image, under both names"
mkdir "$work/new" && git -C "$root" archive "$new" | tar xf - -C "$work/new" || stop "could not read $new"
docker build -q -t "$me/new" --build-arg VERSION=0.0.0-check "$work/new" > "$work/build.log" 2>&1 || { tail -n 30 "$work/build.log"; stop "the image can't be built"; }
ok "it is built"

# options are what a container has beside its data: ports, restart rule, network and settings.
options() {
  docker inspect -f '{{json .HostConfig.PortBindings}} {{.HostConfig.RestartPolicy.Name}} {{.HostConfig.RestartPolicy.MaximumRetryCount}} {{.HostConfig.NetworkMode}}' "$1"
  docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$1" | grep -v -e '^PATH=' -e '^$' | sort
}
# storage is where a container has its data.
storage() { docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Type}} {{.Source}}{{end}}{{end}}' "$1"; }
# alone: one container runs, and no other starts with the computer, which would be a second one on the same data.
alone() {
  local name
  is "$(ours | wc -l | tr -d ' ')" 1 || return 1
  for name in $(ours -a); do
    [ "$name" = "$(ours)" ] || is "$name: $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' "$name")" "$name: no" || return 1
  done
}
# last: one container is left, under the name its owner's schedule has, and no file with the secret key.
last() { is "$(ours -a)" "$me-$own" && is "$(find "$install" -name '*.env' ! -name .env)" "" && docker exec "$me-$own" ./dsforms user list > /dev/null; }

# travels takes one reader's lines from the plan: they work, or answer with an error where the plan has one. A line that
# "breaks" is not typed: something outside, such as a full disk, kept it from working.
travels() {
  local plan=$1 what line said looked=0 broke=""
  while IFS=$'\t' read -r what line; do
    case "$what" in
      breaks) broke=" after an error at: $(printf '%.60s' "$line")" ;;
      type | error)
        if typed "$line"; then said=type; else said=error; fi
        [ "$said" = "$what" ] || { sed 's/^/      /' "$plan"; tail -n 20 "$work/typed.log"; bad "GRD-R9 $(basename "$plan"): want \"$what\" from: $line"; exit 1; } ;;
      file) image_file "$line" ;;
      copy) [ -n "$copied" ] || copies '^docker exec ' && copied=1 ;;
      look)
        looked=$((looked + 1))
        serving || { bad "GRD-R9 $(basename "$plan"): it answers$broke"; exit 1; }
        check "GRD-AC15 $line runs, everybody is there, and a message comes in$broke" is_there "$line"
        [ -z "${had:-}" ] || check "GRD-R9 alone, with the options and the data of the one before$broke" stands ;;
      end) check "GRD-R9 one is left, with its own name$broke" last ;;
    esac
  done < "$plan"
  [ "$looked" -gt 1 ] || bad "$plan looks $looked times"
}
# is_there: what an owner sees, and one more message while all of them fit on the first page of the form.
is_there() {
  case "$1" in new) called formward ;; *) called dsforms ;; esac || return 1
  signs_in admin admin || { echo "admin can't sign in"; return 1; }
  for text in "written before" "just before the upgrade" "$newest"; do shown "$text" || { echo "not shown: $text"; return 1; }; done
  [ "$written" -lt 15 ] || return 0
  newest="message $((++written))"
  stored "$newest"
}
stands() { alone && is "$(options "$(ours)")" "$had" && is "$(storage "$(ours)")" "$at" && is "$(data_files "$(ours)")" dsforms.db; }
copied=""

echo "== the reader's lines"
mkdir "$work/plans"
[ "$guide" -ef "$work/new/docs/upgrading.md" ] || cp "$guide" "$work/new/docs/upgrading.md"
if (cd "$work/new" && T12_PLANS="$work/plans" go test . -count=1 -run 'TestNoStepOfTheGuideLosesTheData$') > "$work/go.log" 2>&1; then
  ok "GRD-R9 no step loses the data when the containers are only names"
else
  cat "$work/go.log"
  bad "GRD-R9 no step loses the data when the containers are only names"
  exit 1
fi
name=$(find "$work/plans" -name 'forward-to-stay.*.stays.00' ! -name '*.dsforms.*' | sed -E 's|.*/forward-to-stay\.(.*)\.stays\.00|\1|')
[ -n "$name" ] || { bad "GRD-R9 the guide has a line for a container with another name"; exit 1; }

# starts takes one start of 1.1.0: what it is, then the words after "docker run -d".
starts() {
  echo "== 1.1.0, $1"
  shift
  earlier
  no_copies
  docker run -d --pull=never --name "$me-$own" "$@" -e SECRET_KEY='only for "this" $check=' -e 'SMTP_FROM=A "B c" <a@example.com>' "$me/dsforms:latest" > "$work/run.log" 2>&1 || { cat "$work/run.log"; bad "it starts"; exit 1; }
  starts_with_messages
  had=$(options "$me-$own") at=$(storage "$me-$own")
}
ends() { docker rm -f -v "$me-$own" > /dev/null; } # with -v a volume without a name goes too
# one_container takes one start through the guide: forward, back, forward, back and forward.
one_container() {
  local kind=$1
  shift
  starts "$@"
  copied=""
  # The two without a name of their own type the name of the guide.
  travels "$work/plans/forward-to-stay.$own.$kind.00"
  ends
}

check "the README of 1.1.0 has the volume dsforms_data, no --rm and no --restart" is \
  "$(blocks "$(page v1.1.0 README.md)" bash "" '^docker run ' | grep -oE -e '--rm|--restart|-v [^ ]*')" "-v dsforms_data:/data"
one_container stays "as its README starts it" -p "$port:8080" -v "$me-dsforms_data:/data"
one_container rm "started with --rm and no place for the data" --rm -p "$port:8080"
one_container stays "with its data in a folder" -p "$port:8080" -v "$work/folder:/data" --restart unless-stopped
own=$name
one_container stays "with names of its own ($own), 127.0.0.1 and --restart always" -p "127.0.0.1:$port:8080" -v "$me-other:/data" --restart always
own=dsforms

# Each round begins and ends with the old version, so one install takes them all.
copied=1 # above
starts "an error at each line" -p "$port:8080" -v "$me-errors:/data" --restart always
for plan in "$work"/plans/back-*.dsforms.stays.*; do
  case "$plan" in *.00) ;; *) travels "$plan" ;; esac
done
ends
had="" at=""

# own_file writes a deployment page's Compose file, as an owner has it: without a mail server, for this address.
own_file() {
  blocks "$(page "$1" docs/deployment.md)" yaml "" '^    image: ' > "$work/page.yml" || { bad "docs/deployment.md of $1 has a Compose file"; exit 1; }
  sed -e "s|ghcr.io/barancezayirli/|$me/|" -e "s|BASE_URL=.*|BASE_URL=$site|" -e '/SMTP_/d' "$work/page.yml" > docker-compose.yml
}
# image_line puts another image in the file.
image_line() { sed "s|^ *image: .*|    image: $1|" docker-compose.yml > "$work/edited.yml" && cp "$work/edited.yml" docker-compose.yml; }
# image_file is the reader's editor: "latest" is the image line of the guide, and "old" the one of its way back.
image_file() {
  local line section='compose.*image|image.*compose' wanted='^ *image: .*:latest'
  [ -f docker-compose.yml ] && grep -q '^ *image: ' docker-compose.yml || return 0 # built from the source
  [ "$1" = new ] || wanted='^ *image: .*:1\.1\.0$'
  line=$(blocks "$guide" yaml "" "$wanted") || { bad "the guide has an image line like $wanted"; exit 1; }
  line=${line##* }
  image_line "$me/${line##*/}"
}
# composed_with takes a Compose install through every plan of one kind.
composed_with() {
  for plan in "$work"/plans/"$1".*; do
    travels "$plan"
    check "GRD-AC15 one container, on the same volume, and one data file" one_service
    # The next one begins with the old version.
    begins
  done
}
one_service() { is "$(ours | wc -l | tr -d ' ')" 1 && is "$(docker volume ls -q --filter "name=^${me}_")" "$volume" && is "$(data_files "$(ours)")" dsforms.db; }
begins() { image_file old; [ -f Dockerfile ] && source_of v1.3.0; up; }

for file in "its own file, and the old image name" "our new file"; do
  echo "== 1.1.0 with Compose: $file"
  earlier
  no_copies
  own_file v1.1.0
  here
  up
  starts_with_messages
  volume="${me}_dsforms_data"
  copies '^docker compose exec '
  if [ "$file" = "our new file" ]; then
    own_file "$new"
    check "GRD-R7 our new file has the new image name" grep -q "image: $me/formward:latest" docker-compose.yml
    travels "$work/plans/compose.image.00"
  else
    composed_with compose.image
  fi
  docker compose down --volumes --timeout 1 > /dev/null 2>&1
done

echo "== 1.1.0 with the old docker-compose"
earlier
no_copies
own_file v1.1.0
sed "s|\"8080:8080\"|\"127.0.0.1:$port:8080\"|" docker-compose.yml > "$work/edited.yml" && cp "$work/edited.yml" docker-compose.yml
export COMPOSE_FILE=docker-compose.yml
typed "docker-compose up -d" || { cat "$work/typed.log"; bad "it starts"; exit 1; }
starts_with_messages
copies '^docker compose exec ' old
travels "$work/plans/compose-old.image.00"
check "GRD-AC15 one container, on the same volume, and one data file" one_service
typed "docker-compose down --volumes" || bad "it ends"
export COMPOSE_FILE=docker-compose.yml:here.yml

echo "== 1.3.0 built from its source"
no_copies
printf 'SECRET_KEY=only-for-this-check-0123456789abcdef\nBASE_URL=%s\n' "$site" > .env
source_of v1.3.0
here
up
starts_with_messages
volume=""
copies '^docker compose exec '
composed_with compose.source

ends_with_result
