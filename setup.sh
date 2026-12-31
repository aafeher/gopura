#!/usr/bin/env bash
# Prepares an installation: asks for what it cannot know, and makes .env, secrets/ and data/.
# It can be run again. It adds what is missing and never changes what is there, except for secrets/keycloak.conf, which it
# always derives from the other files, and the end of the line in secrets/mail-password, which it removes.
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: ./setup.sh [OPTION...]

Prepares an installation. Asks for every answer that is not given as an option.

  --host NAME               host name of the installation, for example gopura.example.org
  --certificate TYPE        automatic, own or behind-proxy, see docs/operations.md
  --certificate-file FILE   with own: the certificate and its intermediates, as PEM
  --key-file FILE           with own: the private key, as PEM
  --trusted-proxy ADDRESS   with behind-proxy: address or network of the proxy that handles TLS. "local" if it runs on
                            this server, outside of a container
  --language TAG            language for whoever has not chosen one, for example en
  --time-zone NAME          time zone of the organization, for example Europe/Budapest
  --administrator-username NAME, --administrator-given-name NAME, --administrator-family-name NAME,
  --administrator-email ADDRESS
                            the first administrator. The password for the first sign-in is made by this script.
  --mail-host NAME          mail server, or "none" to go without one for now
  --mail-encryption TYPE    starttls, tls or none
  --mail-port PORT          port of the mail server, 587, 465 or 25 depending on the encryption
  --mail-user NAME          user name at the mail server, or "none"
  --mail-password-file FILE file that contains the password of that user
  --mail-from ADDRESS       address of the sender
  --backup-key-file FILE    new file for the private key of the backups, for an installation without a person. Otherwise the
                            key is shown once. It belongs to another place than this server.
  --help                    print this text
EOF
}

fail() {
  printf '%s\n' "$@" >&2
  exit 1
}

host="" certificate="" certificate_file="" key_file="" trusted_proxy="" language="" time_zone=""
administrator_username="" administrator_given_name="" administrator_family_name="" administrator_email=""
mail_host="" mail_encryption="" mail_port="" mail_user="" mail_password_file="" mail_from="" backup_key_file=""
while (($# > 0)); do
  case $1 in
  --help | -h)
    usage
    exit 0
    ;;
  --host | --certificate | --certificate-file | --key-file | --trusted-proxy | --mail-host | --mail-encryption | \
    --mail-port | --mail-user | --mail-password-file | --mail-from | --language | --time-zone | --administrator-username | \
    --administrator-given-name | --administrator-family-name | --administrator-email | --backup-key-file)
    [[ -n ${2:-} ]] || fail "$1 needs a value." "./setup.sh --help lists the options."
    name=${1#--}
    printf -v "${name//-/_}" '%s' "$2"
    shift 2
    ;;
  *) fail "Unknown option: $1" "./setup.sh --help lists the options." ;;
  esac
done

# Paths in the answers count from where the person is, everything else from this folder.
start=$PWD
absolute() { if [[ $1 == /* ]]; then printf '%s' "$1"; else printf '%s/%s' "$start" "$1"; fi; }
cd "$(dirname "${BASH_SOURCE[0]}")"
umask 077
. deploy/images.sh

command -v docker >/dev/null || fail "Docker is missing. Install Docker Engine: https://docs.docker.com/engine/install/"
docker compose version >/dev/null 2>&1 || fail "The Compose plugin of Docker is missing: https://docs.docker.com/compose/install/linux/"
docker info >/dev/null 2>&1 || fail "Docker does not answer. Is it running, and may $(id -un) use it?"
docker_version=$(docker version --format '{{.Server.Version}}' 2>/dev/null || true)
if [[ $docker_version =~ ^([0-9]+)\. ]] && ((BASH_REMATCH[1] < 28)); then
  # Before that, neighbors in the same network reach ports that are only for 127.0.0.1.
  fail "Docker $docker_version is too old, 28 is needed. Update it: https://docs.docker.com/engine/install/"
fi

# Prints the value of a setting in .env.
setting() { if [[ -f .env ]]; then sed -n "s/^$1=//p" .env | tail -n 1; fi; }

# ask VARIABLE SETTING OPTION QUESTION CHECK [DEFAULT]: takes the answer from .env, from the option or from the person.
ask() {
  local variable=$1 setting=$2 option=$3 question=$4 check=$5 default=${6:-} given=${!1} present problem
  present=$(setting "$setting")
  if [[ -n $present ]]; then
    problem=$("$check" "$present")
    [[ -z $problem ]] || fail "$setting in .env: $problem" "Write it without quotes."
    if [[ -n $given && $given != "$present" ]]; then
      fail "$setting is already \"$present\" in .env, and setup.sh changes nothing that is there." "Edit .env to change it."
    fi
    printf -v "$variable" '%s' "$present"
    return
  fi
  if [[ -n $given ]]; then
    problem=$("$check" "$given")
    [[ -z $problem ]] || fail "$option: $problem"
    return
  fi
  [[ -t 0 ]] || fail "$option is missing, and nobody can be asked." "./setup.sh --help lists the options."
  while true; do
    read -r -p "$question${default:+ [$default]}: " given || fail "" "Stopped. Nothing is lost, run ./setup.sh again."
    given=${given:-$default}
    problem=$("$check" "$given")
    if [[ -z $problem ]]; then break; fi
    echo "  $problem"
  done
  printf -v "$variable" '%s' "$given"
}

# The checks print what is wrong, or nothing. They run in a process of their own. LC_ALL keeps "a-z" to the 26 letters: in
# many languages it contains others too.
check_host() {
  LC_ALL=C
  local label='[a-z0-9]([a-z0-9-]*[a-z0-9])?'
  if [[ $1 =~ ^[0-9.]+$ || ! $1 =~ ^$label(\.$label)*$ || ${#1} -gt 253 ]]; then
    echo "\"$1\" is not a host name like gopura.example.org. Leave out https:// and the port, and use small letters."
  fi
}

check_certificate() {
  case $1 in
  automatic | own | behind-proxy) ;;
  *) echo "\"$1\" is none of automatic, own, behind-proxy." ;;
  esac
}

# One address or network, not all of them.
is_address() {
  local octet='(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])' rest
  if [[ $1 =~ ^$octet(\.$octet){3}(/([1-9]|[12][0-9]|3[0-2]))?$ ]]; then return; fi
  if [[ ! $1 =~ ^([0-9a-fA-F:]+)(/([1-9][0-9]?|1[01][0-9]|12[0-8]))?$ ]]; then return 1; fi
  rest=${BASH_REMATCH[1]}
  local group='[0-9a-fA-F]{1,4}'
  if [[ $rest == *::* ]]; then
    # "::" stands for at least one group of zeros, and may occur once.
    [[ ${rest/::/} != *::* && ${rest/::/:0:} =~ ^:?$group(:$group){0,7}:?$ ]]
  else
    [[ $rest =~ ^$group(:$group){7}$ ]]
  fi
}

# Several, separated by spaces.
check_addresses() {
  local address
  for address in $1; do
    if ! is_address "$address"; then
      echo "\"$address\" is neither an address like 192.0.2.10, nor a network like 192.0.2.0/24, nor local."
      return
    fi
  done
}

check_mail_host() {
  LC_ALL=C
  local label='[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?'
  if [[ ! $1 =~ ^$label(\.$label)*$ ]]; then
    echo "\"$1\" is not a host name like mail.example.org. Leave out smtp:// and the port."
  fi
}

check_mail_encryption() {
  case $1 in
  starttls | tls | none) ;;
  *) echo "\"$1\" is none of starttls, tls, none." ;;
  esac
}

check_port() {
  if [[ ! $1 =~ ^[1-9][0-9]{0,4}$ ]] || (($1 > 65535)); then echo "\"$1\" is not a port."; fi
}

check_mail_user() {
  # Docker Compose would replace or cut these.
  if [[ $1 == *[[:space:]\"\'\$\#\\]* ]]; then echo "The user name contains a space or one of \" ' \$ # \\."; fi
}

check_mail_from() { check_email "$1" gopura@example.org; }
check_email() {
  LC_ALL=C
  local label='[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?' name='[A-Za-z0-9_%+-]+' before=${1%@*}
  if [[ ! $1 =~ ^$name(\.$name)*@$label(\.$label)*$ || ${#before} -gt 64 ]]; then
    echo "\"$1\" is not an address like ${2:-jane@example.org}."
  fi
}

# The languages are the folders with texts.
languages=""
for folder in locales/*/; do
  folder=${folder%/}
  languages+=${languages:+, }${folder##*/}
done
check_language() {
  if [[ ", $languages, " != *", $1, "* || $1 == *,* ]]; then echo "\"$1\" is none of $languages."; fi
}

check_time_zone() {
  LC_ALL=C
  # The folder also holds lists, which are no time zones.
  local zones=/usr/share/zoneinfo
  if [[ ! $1 =~ ^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+)*$ || $1 == Local ]] ||
    [[ -f $zones/UTC && $(head -c 4 "$zones/$1" 2>/dev/null) != TZif ]]; then
    echo "\"$1\" is not a time zone like Europe/Budapest or UTC."
  fi
}

# The time zone of this server, if it says so.
time_zone_here() {
  local zone
  zone=$(readlink /etc/localtime 2>/dev/null || true)
  zone=${zone##*/zoneinfo/}
  if [[ -z $zone || $zone == /* || -n $(check_time_zone "$zone") ]]; then zone=UTC; fi
  echo "$zone"
}

# The portal and the sign-in engine have the same rules.
check_username() {
  LC_ALL=C
  if [[ ! $1 =~ ^[a-z0-9][a-z0-9._-]+[a-z0-9]$ || ${#1} -gt 255 ]]; then
    echo "\"$1\" is not a user name like jane.doe: at least three small letters, digits, dots, hyphens or underscores."
  fi
}

check_name() {
  # The sign-in engine refuses most of these, and Docker Compose would replace or cut the others.
  local wrong='[][:cntrl:]<>&"$%!#?;*~/\\|^=[{}()]'
  # Apart from the others: without UTF-8 a list would contain its bytes, and they occur in letters.
  if [[ $1 =~ $wrong || $1 == *§* || $1 == \'* || $1 != *[![:space:]]* || $1 == [[:space:]]* || $1 == *[[:space:]] || ${#1} -gt 255 ]]; then
    echo "\"$1\" cannot be a name here. Leave out signs like \" \$ # & / and spaces at the ends."
  fi
}

check_subnet() {
  if [[ $1 != *.*/* ]] || ! is_address "$1"; then echo "\"$1\" is not a network like 198.18.71.0/28."; fi
}

check_pem_certificate() { check_pem "$(absolute "$1")" 'CERTIFICATE'; }
check_pem_key() { check_pem "$(absolute "$1")" '[A-Z ]*PRIVATE KEY'; }
check_pem() {
  if [[ ! -r $1 || -d $1 ]]; then
    echo "The file \"$1\" cannot be read."
  elif grep -q 'ENCRYPTED' -- "$1"; then
    echo "$1 is protected with a password. The proxy needs a key without one."
  elif ! grep -q -e "^-----BEGIN $2-----" -- "$1"; then
    echo "$1 does not contain what is needed, in the format PEM."
  fi
}

subnet=$(setting GOPURA_SUBNET)
subnet=${subnet:-198.18.71.0/28}
problem=$(check_subnet "$subnet")
[[ -z $problem ]] || fail "GOPURA_SUBNET in .env: $problem" "Write it without quotes."
# Requests from the server itself arrive from the first address of the network.
first=${subnet%/*}
gateway=${first%.*}.$((${first##*.} + 1))

ask host GOPURA_HOST --host "Host name of the installation" check_host
if [[ -z $certificate && -z $(setting GOPURA_CERTIFICATE) && -t 0 ]]; then
  cat <<'EOF'
Certificate:
  automatic      from Let's Encrypt, if the internet reaches this server
  own            you have the files
  behind-proxy   another proxy handles TLS
EOF
fi
ask certificate GOPURA_CERTIFICATE --certificate "Type of certificate" check_certificate automatic
if [[ $certificate == behind-proxy ]]; then
  if [[ $trusted_proxy == local ]]; then trusted_proxy=$gateway; fi
  if [[ -z $trusted_proxy && -z $(setting GOPURA_TRUSTED_PROXY) && -t 0 ]]; then
    echo "If the other proxy runs on this server, outside of a container, its address is $gateway."
  fi
  ask trusted_proxy GOPURA_TRUSTED_PROXY --trusted-proxy "Address of that proxy" check_addresses "$gateway"
elif [[ -n $trusted_proxy ]]; then
  fail "--trusted-proxy belongs only to the type behind-proxy, but this is $certificate."
fi

# number ADDRESS: an IPv4 address as a number.
number() {
  local a b c d
  IFS=. read -r a b c d <<<"$1"
  echo $(((10#$a << 24) + (10#$b << 16) + (10#$c << 8) + 10#$d))
}

# includes_gateway ADDRESSES: whether one of these addresses or networks is, or contains, the one of this server.
includes_gateway() {
  local entry bits mask here
  here=$(number "$gateway")
  for entry in $1; do
    [[ $entry != *:* ]] || continue
    bits=32
    if [[ $entry == */* ]]; then bits=${entry#*/}; fi
    mask=$(((0xffffffff << (32 - 10#$bits)) & 0xffffffff))
    if ((($(number "${entry%/*}") & mask) == (here & mask))); then return; fi
  done
  return 1
}

http_port=$(setting GOPURA_HTTP_PORT) https_port=$(setting GOPURA_HTTPS_PORT)
if [[ $certificate == behind-proxy ]]; then
  # Docker gives some visitors the same address as the server itself. If they reached the port, they could pretend to have
  # any address.
  local_proxy=no
  if [[ " $trusted_proxy " == *" $gateway "* ]]; then local_proxy=yes; fi
  if [[ $local_proxy == yes ]]; then http_port=${http_port:-127.0.0.1:8080}; fi
  if [[ $local_proxy == yes && $http_port != 127.0.0.1:* ]]; then
    fail "With a proxy on this server nobody else may reach the port. Write into .env, then run ./setup.sh again:" \
      "GOPURA_HTTP_PORT=127.0.0.1:8080" "GOPURA_HTTPS_PORT=127.0.0.1:0"
  fi
  if [[ $local_proxy == no && $http_port != 127.0.0.1:* ]] && includes_gateway "$trusted_proxy"; then
    fail "The network that you trust contains $gateway, and Docker gives this address to some visitors too." \
      "Name only the address of the other proxy."
  fi
  if [[ $local_proxy == no && $http_port == 127.0.0.1:* ]] && ! includes_gateway "$trusted_proxy"; then
    fail "Only this server reaches the port $http_port, but .env does not trust its address. Write into .env:" \
      "GOPURA_TRUSTED_PROXY=$gateway"
  fi
  # Port 0 is any free one: nothing answers there, and the other proxy may use 443.
  https_port=${https_port:-127.0.0.1:0}
fi

if [[ $certificate == own ]]; then
  stored=secrets/certificate
  for part in certificate key; do
    variable=${part}_file
    if [[ ! -s $stored/$part.pem ]]; then
      ask "$variable" "" "--${part}-file" "File with the $part" "check_pem_$part"
      printf -v "$variable" '%s' "$(absolute "${!variable}")"
    elif [[ -z ${!variable} ]]; then
      printf -v "$variable" '%s' "$stored/$part.pem"
    elif ! cmp -s "$(absolute "${!variable}")" "$stored/$part.pem"; then
      fail "There is already another file, and setup.sh changes nothing that is there. To replace it:" \
        "Copy the new one over $stored/$part.pem, then: docker compose restart proxy"
    fi
  done
  if command -v openssl >/dev/null; then
    public=$(openssl x509 -noout -pubkey -in "$certificate_file") || fail "$certificate_file is not a certificate."
    # An empty password, so that nobody is asked for one.
    [[ $public == "$(openssl pkey -pubout -passin pass: -in "$key_file")" ]] ||
      fail "The certificate and the key do not belong together:" "$certificate_file" "$key_file"
    match=$(openssl x509 -noout -checkhost "$host" -in "$certificate_file" 2>&1 || true)
    if [[ $match != *"does match"* ]]; then
      echo "Warning: the certificate is not for $host. Browsers will refuse it." >&2
    fi
  fi
elif [[ -n $certificate_file$key_file ]]; then
  fail "--certificate-file and --key-file belong only to the type own, but this is $certificate."
fi

# Nobody is asked in an automated installation that does not name it.
if [[ ! -t 0 && -z $language && -z $(setting GOPURA_LANGUAGE) ]]; then language=en; fi
ask language GOPURA_LANGUAGE --language "Default language ($languages)" check_language en

if [[ -z $(setting GOPURA_TIME_ZONE) ]]; then
  time_zone_usual=$(time_zone_here)
  if [[ ! -t 0 && -z $time_zone ]]; then time_zone=$time_zone_usual; fi
fi
ask time_zone GOPURA_TIME_ZONE --time-zone "Time zone" check_time_zone "${time_zone_usual:-}"

# Like the mail server, the administrator can be added later in an automated installation.
if [[ -t 0 || -n $administrator_username$administrator_given_name$administrator_family_name$administrator_email ]] ||
  { [[ -f .env ]] && grep -q '^GOPURA_ADMINISTRATOR_' .env; }; then
  if [[ -t 0 && -z $administrator_username && -z $(setting GOPURA_ADMINISTRATOR_USERNAME) ]]; then
    echo "The first administrator, who then invites everybody else:"
  fi
  ask administrator_username GOPURA_ADMINISTRATOR_USERNAME --administrator-username "User name" check_username
  ask administrator_given_name GOPURA_ADMINISTRATOR_GIVEN_NAME --administrator-given-name "Given name" check_name
  ask administrator_family_name GOPURA_ADMINISTRATOR_FAMILY_NAME --administrator-family-name "Family name" check_name
  ask administrator_email GOPURA_ADMINISTRATOR_EMAIL --administrator-email "E-mail address" check_email
fi

# The mail server can be added later: without one, only what needs an e-mail does not work. So nobody is asked in an
# automated installation that does not name it.
if [[ (-z $mail_host || $mail_host == none) && -z $(setting GOPURA_MAIL_HOST) ]]; then
  if [[ -n $mail_encryption$mail_port$mail_user$mail_password_file$mail_from ]]; then
    fail "The other options for mail need --mail-host with the name of a server."
  fi
  if [[ ! -t 0 ]]; then mail_host=none; fi
fi
if [[ -f .env ]]; then
  # The portal would not start with these.
  while IFS='=' read -r name value; do
    case $name in
    GOPURA_MAIL_*)
      if [[ -z $value || ($value == none && $name != GOPURA_MAIL_ENCRYPTION) ]]; then
        fail "$name in .env has no value. Delete the whole line if you do not need it."
      elif [[ -z $(setting GOPURA_MAIL_HOST) ]]; then
        fail "$name in .env is useless without GOPURA_MAIL_HOST." \
          "Delete every line that begins with GOPURA_MAIL_ to go without a mail server."
      fi
      ;;
    esac
  done <.env
fi
mail_password=""
if [[ $mail_host == none && -z $(setting GOPURA_MAIL_HOST) ]]; then
  mail_host=""
else
  ask mail_host GOPURA_MAIL_HOST --mail-host 'Mail server, or "none" to add it later' check_mail_host none
  if [[ $mail_host == none ]]; then mail_host=""; fi
fi
if [[ -n $mail_host ]]; then
  # Where nobody can be asked, the usual answers count.
  if [[ ! -t 0 && -z $mail_encryption && -z $(setting GOPURA_MAIL_ENCRYPTION) ]]; then mail_encryption=starttls; fi
  if [[ -z $mail_encryption && -z $(setting GOPURA_MAIL_ENCRYPTION) && -t 0 ]]; then
    cat <<'EOF'
Encryption:
  starttls   usual with port 587
  tls        usual with port 465
  none       only for a server in your own network that asks for no password
EOF
  fi
  ask mail_encryption GOPURA_MAIL_ENCRYPTION --mail-encryption "Encryption" check_mail_encryption starttls
  case $mail_encryption in
  starttls) mail_port_usual=587 ;;
  tls) mail_port_usual=465 ;;
  *) mail_port_usual=25 ;;
  esac
  if [[ ! -t 0 && -z $mail_port && -z $(setting GOPURA_MAIL_PORT) ]]; then mail_port=$mail_port_usual; fi
  ask mail_port GOPURA_MAIL_PORT --mail-port "Port of the mail server" check_port "$mail_port_usual"
  if [[ $mail_encryption == none ]]; then
    if [[ -n $mail_password_file || -n $(setting GOPURA_MAIL_USER) || (-n $mail_user && $mail_user != none) ]]; then
      fail "Without encryption everybody on the way could read the password for the mail server." \
        "Choose starttls or tls, or a server that asks for no password."
    fi
    mail_user=none
  elif [[ -z $mail_user && -z $(setting GOPURA_MAIL_USER) ]] && [[ ! -t 0 || -n $(setting GOPURA_MAIL_FROM) ]]; then
    # The second case is an earlier answer.
    mail_user=none
  else
    ask mail_user GOPURA_MAIL_USER --mail-user 'User name there, or "none"' check_mail_user none
  fi
  if [[ $mail_user == none ]]; then
    mail_user=""
    [[ -z $mail_password_file ]] || fail "--mail-password-file needs --mail-user."
  fi
  ask mail_from GOPURA_MAIL_FROM --mail-from "Address of the sender" check_mail_from
  if [[ -n $mail_password_file ]]; then
    mail_password_file=$(absolute "$mail_password_file")
    [[ -r $mail_password_file && ! -d $mail_password_file ]] ||
      fail "--mail-password-file: The file \"$mail_password_file\" cannot be read."
    # Only once, because it can be a pipe.
    mail_password=$(<"$mail_password_file")
    # The end of the line of Windows.
    mail_password=${mail_password%$'\r'}
    [[ -n $mail_password ]] || fail "--mail-password-file: The file \"$mail_password_file\" is empty."
    [[ $mail_password != *$'\n'* ]] || fail "--mail-password-file: The file \"$mail_password_file\" has more than one line."
  fi
  if [[ -n $mail_user ]]; then
    stored=""
    if [[ -f secrets/mail-password ]]; then stored=$(<secrets/mail-password); fi
    if [[ -n $stored ]]; then
      if [[ -n $mail_password && $mail_password != "$stored" ]]; then
        fail "There is already another password, and setup.sh changes nothing that is there. To replace it:" \
          "Empty the file secrets/mail-password, then run ./setup.sh again."
      fi
      if [[ -z $(setting GOPURA_MAIL_USER) ]]; then echo "The password that is in secrets/mail-password is kept."; fi
      mail_password=""
    elif [[ -n $mail_password ]]; then
      :
    elif [[ -t 0 ]]; then
      while [[ -z $mail_password ]]; do
        IFS= read -r -s -p "Password of $mail_user (it stays invisible): " mail_password ||
          fail "" "Stopped. Nothing is lost, run ./setup.sh again."
        echo
      done
    else
      fail "--mail-password-file is missing, and nobody can be asked." "./setup.sh --help lists the options."
    fi
  fi
fi

backup_key=secrets/backup-public-key
if [[ -n $backup_key_file && ! -s $backup_key ]]; then
  backup_key_file=$(absolute "$backup_key_file")
  [[ ! -e $backup_key_file ]] || fail "--backup-key-file: \"$backup_key_file\" exists already."
  [[ -d $(dirname "$backup_key_file") && -w $(dirname "$backup_key_file") ]] ||
    fail "--backup-key-file: \"$backup_key_file\" cannot be written."
fi

# A new password would not open the old database.
project=${COMPOSE_PROJECT_NAME:-$(setting COMPOSE_PROJECT_NAME)}
volume=${project:-gopura}_database
if [[ ! -s secrets/database-postgres ]] && docker volume inspect "$volume" >/dev/null 2>&1; then
  fail "There is a database of an earlier installation, but secrets/database-postgres is missing." \
    "Bring back the folder secrets/ from a copy." \
    "Only if you do not need the old data: docker volume rm $volume"
fi

# Before anything is made, because this can fail. An installation with images of a release keeps them: another release is an
# update.
image="" keycloak_image="" pull=""
present=0
for name in GOPURA_IMAGE GOPURA_KEYCLOAK_IMAGE GOPURA_PULL; do
  if [[ -n $(setting "$name") ]]; then present=$((present + 1)); fi
done
if ((present == 0)); then
  version=$(checked_out_release) || exit 1
  if [[ -n $version ]]; then
    echo "Checking and downloading the images of Gopura $version."
    if ! image=$(release_image gopura "$version") || ! keycloak_image=$(release_image gopura-keycloak "$version") ||
      ! docker pull --quiet "$image" >/dev/null || ! docker pull --quiet "$keycloak_image" >/dev/null; then
      fail "The images are not here, see above. Nothing has been made or changed. Run ./setup.sh again when the problem is solved."
    fi
    pull=missing
    if [[ -f .env ]]; then echo "The next \"docker compose up --detach --wait\" replaces the images that were built here by those of the release."; fi
  fi
elif ((present < 3)); then
  fail "Of GOPURA_IMAGE, GOPURA_KEYCLOAK_IMAGE and GOPURA_PULL only some are in .env, and they belong together." \
    "Remove them, then run ./setup.sh again."
fi

# Writes standard input into a file that does not exist yet. An interrupted run leaves no half-written file.
part=""
trap 'if [[ -n $part ]]; then rm -f "$part"; fi' EXIT
create() {
  local path=$1 mode=$2
  if [[ -L $path ]]; then path=$(readlink -f "$path"); fi
  part=$(mktemp "$path.XXXXXX")
  cat >"$part"
  chmod "$mode" "$part"
  mv "$part" "$path"
  part=""
  echo "Made $1"
}

if [[ ! -s secrets/portal-key ]] && docker volume inspect "$volume" >/dev/null 2>&1; then
  echo "Warning: secrets/portal-key is made anew, but the sign-in engine of the earlier installation knows another one." >&2
  echo "Bring it back from a copy, or see \"The portal is refused\" in docs/operations.md." >&2
fi

mkdir -p secrets/certificate data/proxy data/status
# Only the owner may enter the folder. The files in it are readable, because every service runs as a user of its own and
# gets only its files.
chmod 700 secrets data
# The portal reads there what the scripts have done.
if [[ -O data/status ]]; then chmod 755 data/status; fi
for name in database-postgres database-owner database-app database-keycloak keycloak-setup portal-key; do
  if [[ ! -s secrets/$name ]]; then
    create "secrets/$name" 644 < <(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
  fi
done
# Works once. Short enough to be typed: 96 random bits in groups of six.
if [[ ! -s secrets/administrator-password ]]; then
  create secrets/administrator-password 644 < <(od -An -N12 -tx1 /dev/urandom | tr -d ' \n' | sed 's/....../&-/g;s/-$//')
fi
# Two of them again, in the form that the sign-in engine reads. The portal uses the temporary access once, to make its
# own, and removes it.
keycloak_conf="db-password=$(<secrets/database-keycloak)
bootstrap-admin-client-id=gopura-setup
bootstrap-admin-client-secret=$(<secrets/keycloak-setup)"
if [[ ! -s secrets/keycloak.conf || $(<secrets/keycloak.conf) != "$keycloak_conf" ]]; then
  create secrets/keycloak.conf 644 <<<"$keycloak_conf"
fi

# Docker needs this file, also without a password.
if [[ ! -e secrets/mail-password ]]; then create secrets/mail-password 644 </dev/null; fi
if [[ -s secrets/mail-password && -z $(tail -c 1 secrets/mail-password) ]]; then
  # The sign-in engine would send the end of the line as a part of the password. Editors add it.
  if [[ -z $mail_password ]]; then mail_password=$(<secrets/mail-password); fi
fi
if [[ -n $mail_password ]]; then
  # Into the same file, not a new one: a running service then sees it at once.
  printf '%s' "$mail_password" >secrets/mail-password
  echo "Wrote secrets/mail-password"
fi

if [[ $certificate == own ]]; then
  if [[ ! -s secrets/certificate/certificate.pem ]]; then
    create secrets/certificate/certificate.pem 600 <"$certificate_file"
  fi
  if [[ ! -s secrets/certificate/key.pem ]]; then create secrets/certificate/key.pem 600 <"$key_file"; fi
fi

# The services read these from the checkout, each as a user of its own. Git leaves out the rights that the umask forbids.
chmod a+r deploy/proxy/Caddyfile
chmod a+rx deploy/postgres/init.sh

# The proxy runs as the owner of this folder, or as an ordinary user if that is root.
proxy_user=$(setting GOPURA_PROXY_USER)
if [[ -z $proxy_user ]]; then
  proxy_user=$(id -u):$(id -g)
  if [[ $(id -u) == 0 ]]; then proxy_user=65532:65532; fi
fi
if [[ $(id -u) == 0 ]]; then chown -R "$proxy_user" data/proxy secrets/certificate; fi

# add NAME VALUE COMMENT...: adds a setting that is missing or empty.
added=()
settings=$(if [[ -f .env ]]; then cat .env; else echo "# Settings of this installation. After a change: docker compose up --detach"; fi)
add() {
  local name=$1 value=$2 line
  shift 2
  if [[ -z $value || -n $(sed -n "s/^$name=//p" <<<"$settings" | tail -n 1) ]]; then return; fi
  settings=$(sed "/^$name=\$/d" <<<"$settings")
  settings+=$'\n'
  for line in "$@"; do settings+=$'\n'"# $line"; done
  settings+=$'\n'"$name=$value"
  added+=("$name")
}
add GOPURA_HOST "$host" "Host name of the installation. Requests for other names are refused."
add GOPURA_CERTIFICATE "$certificate" "Where the certificate comes from: automatic, own or behind-proxy." \
  "With own, the files are certificate.pem and key.pem in secrets/certificate."
add GOPURA_TRUSTED_PROXY "$trusted_proxy" "With behind-proxy: addresses or networks of the other proxy, separated by spaces." \
  "Without it, what that proxy says about the visitor is ignored."
add GOPURA_TLS_MIN tls1.3 "Oldest version of TLS. tls1.2 lets old applications connect."
add GOPURA_HTTP_PORT "${http_port:-80}" "Ports on this server, also with an address in front: 192.0.2.1:80."
add GOPURA_HTTPS_PORT "${https_port:-443}" "The same for HTTPS."
add GOPURA_SUBNET "$subnet" "Network between the services. Change it if your network uses the same addresses." \
  "If its first address is in GOPURA_TRUSTED_PROXY, change it there too."
add GOPURA_PROXY_USER "$proxy_user" "User and group that own data/proxy and secrets/certificate."
add GOPURA_LANGUAGE "$language" "Language for whoever has not chosen one: $languages."
add GOPURA_TIME_ZONE "$time_zone" "Time zone of the organization. Access ends at midnight there."
if [[ -n $image ]]; then
  add GOPURA_IMAGE "$image" "The images of this release. Without these three lines they are built here."
  add GOPURA_KEYCLOAK_IMAGE "$keycloak_image" "The sign-in engine."
  add GOPURA_PULL "$pull" "When they are downloaded."
fi
new_administrator=no
if [[ -n $administrator_username && -z $(setting GOPURA_ADMINISTRATOR_USERNAME) ]]; then new_administrator=yes; fi
add GOPURA_ADMINISTRATOR_USERNAME "$administrator_username" \
  "The first administrator. The portal reads this only as long as there has never been one."
add GOPURA_ADMINISTRATOR_GIVEN_NAME "$administrator_given_name" "Given name."
add GOPURA_ADMINISTRATOR_FAMILY_NAME "$administrator_family_name" "Family name."
add GOPURA_ADMINISTRATOR_EMAIL "$administrator_email" "E-mail address."
add GOPURA_MAIL_HOST "$mail_host" "Mail server."
add GOPURA_MAIL_ENCRYPTION "${mail_host:+$mail_encryption}" "Encryption of the connection to it: starttls, tls or none."
add GOPURA_MAIL_PORT "${mail_host:+$mail_port}" "Its port."
add GOPURA_MAIL_USER "$mail_user" "User name there. The password is in secrets/mail-password."
add GOPURA_MAIL_FROM "$mail_from" "Address of the sender."
if ((${#added[@]} > 0)); then
  create .env 600 <<<"$settings"
fi

docker compose config --quiet || fail "Docker Compose refuses the settings, see above. Correct .env, then run ./setup.sh again."

# The program of the portal makes the key, so that nothing has to be installed on the server. Prints both keys.
new_backup_key() {
  local log image
  local -a get=(docker compose build gopura)
  image=$(setting GOPURA_IMAGE)
  if [[ -n $image ]]; then
    get=(docker pull "$image")
  else
    echo "Building the portal, which also makes the key for backups. The first time this takes a few minutes." >&2
  fi
  # In a variable, because a person needs it only after a failure.
  log=$("${get[@]}" 2>&1) || {
    tail -n 20 <<<"$log" >&2
    return 1
  }
  # Without a log driver the private key does not get into the logs of Docker.
  docker run --rm --pull never --log-driver none --network none --read-only --cap-drop ALL "${image:-gopura:local}" new-backup-key
}
if [[ -s $backup_key && -n $backup_key_file ]]; then
  echo "There is a key for backups already, so nothing was written to \"$backup_key_file\". For a new one delete $backup_key first."
fi
if [[ ! -s $backup_key && (-n $backup_key_file || (-t 0 && -t 1)) ]]; then
  if keys=$(new_backup_key) && [[ $keys == AGE-SECRET-KEY-*$'\n'age1* ]]; then
    if [[ -n $backup_key_file ]]; then
      # Meanwhile somebody else can have made a file there, and could read what is written into it.
      if [[ -e $backup_key_file || -L $backup_key_file ]] ||
        ! (set -o noclobber && printf '%s\n' "${keys%%$'\n'*}" >"$backup_key_file"); then
        fail "\"$backup_key_file\" could not be made, or somebody else has made it meanwhile." "Nothing is lost, run ./setup.sh again."
      fi
      echo "Made $backup_key_file. Move it to another place, and delete it here."
    else
      cat <<EOF

The private key for backups. This is the only time that it is shown, and it is nowhere on this server:

  ${keys%%$'\n'*}

Without it no backup can be restored. Keep it in a safe place away from this server, for example in a password manager.
EOF
      # Until then there is no key, so whoever is interrupted here gets another one the next time.
      read -r -p "Press Enter as soon as you have it: " || fail "" "Stopped. Nothing is lost, run ./setup.sh again."
    fi
    create "$backup_key" 644 <<<"${keys#*$'\n'}"
  fi
  unset keys
fi
if [[ ! -s $backup_key ]]; then
  cat >&2 <<'EOF'

Warning: there is no key for backups yet, so ./backup.sh does not work. Run ./setup.sh again in a terminal, or with
--backup-key-file.
EOF
fi

hint=""
if [[ $certificate == behind-proxy ]]; then
  http_port=$(setting GOPURA_HTTP_PORT)
  if [[ $http_port != *:* ]]; then http_port="port $http_port"; fi
  hint="
The other proxy must forward to $http_port on this server, see \"Certificates\" in docs/operations.md.
"
fi
if [[ -z $mail_host ]]; then
  cat >&2 <<'EOF'

Warning: there is no mail server, so nobody can replace a forgotten password, and nobody gets a message.
Run ./setup.sh again to add one.
EOF
fi
if [[ -z $administrator_username ]]; then
  cat >&2 <<'EOF'

Warning: .env names no first administrator, who could invite the others. Run ./setup.sh again in a terminal, or with the options that begin with --administrator.
EOF
fi
sign_in=""
if [[ $new_administrator == yes ]]; then
  # A screen is for a person. Everything else may be a log.
  start_password="in secrets/administrator-password"
  if [[ -t 1 ]]; then start_password=$(<secrets/administrator-password); fi
  sign_in="
Sign in there as the first administrator:
  User name        $administrator_username
  Start password   $start_password
Have your phone ready: you set up an authenticator app, then choose a password of your own. After that the start
password opens nothing.
"
fi
cat <<EOF

Ready. Next:
  docker compose up --detach --wait     start, the first time takes a few minutes
  https://$host
$sign_in$hint
As soon as it runs, let the server make a backup every night: sudo ./backup.sh --schedule
See "Backup and restore" in docs/operations.md.
EOF
