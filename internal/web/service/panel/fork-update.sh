#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

main=$1
bin=$2
db=$3
status=$4
run_id=$5
tag=$6
archive=$7
proxy=$8
work=
locked=0
restart_needed=0
db_saved=0
installed=()
destinations=()

finish() {
    local code=$? state=success index target restore_failed=0
    trap - EXIT TERM INT
    set +e
    if (( code != 0 )); then
        state=failed
        if (( restart_needed )) && ! service_op stop; then
            # Leave the snapshot intact if the new service could still be writing.
            restore_failed=1
        elif (( restart_needed )); then
            for index in "${installed[@]}"; do
                target=${destinations[index]}
                if [[ -e "$work/backup/$index" || -L "$work/backup/$index" ]]; then
                    mv -fT "$work/backup/$index" "$target" || restore_failed=1
                else
                    rm -f -- "$target" || restore_failed=1
                fi
            done
            if (( db_saved )); then
                for suffix in '' -wal -shm -journal; do
                    if [[ -e "$work/sqlite.db$suffix" ]]; then
                        cp -a -- "$work/sqlite.db$suffix" "$db$suffix" || restore_failed=1
                    else
                        rm -f -- "$db$suffix" || restore_failed=1
                    fi
                done
            fi
            service_op start || restore_failed=1
        fi
    fi
    if (( restore_failed )); then
        echo "Rollback needs attention. Backup directory: $work" >&2
    elif [[ -n "$work" ]]; then
        rm -rf -- "$work"
    fi
    if (( locked )); then
        printf '{"runId":"%s","state":"%s","exitCode":%s,"finishedAt":%s}\n' \
            "$run_id" "$state" "$code" "$(date +%s)" > "$status.$run_id" &&
            mv -f -- "$status.$run_id" "$status"
    fi
    rm -f -- "$0"
    exit "$code"
}

trap finish EXIT
trap 'exit 143' TERM
trap 'exit 130' INT

# The updater outlives the panel. The lock also covers requests arriving just
# after the new binary starts, when the previous process's mutex is gone.
exec 9>"${status}.lock"
flock -n 9
locked=1
exec >>"${status%/*}/fork-update.log" 2>&1
echo "[$(date -Iseconds)] Updating K&K panel to $tag (run $run_id)"

[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-fw[0-9]+)?$ ]]
[[ $archive =~ ^x-ui-linux-(amd64|386|arm64|armv[567]|s390x)\.tar\.gz$ ]]
[[ -f "$main/x-ui" && -d "$bin" ]]
if [[ -d /run/systemd/system ]]; then
    manager=systemd
elif command -v rc-service >/dev/null; then
    manager=openrc
else
    echo 'Could not identify the installed x-ui service' >&2
    exit 1
fi

service_op() {
    local action=$1
    if [[ $manager == systemd ]]; then
        systemctl "$action" x-ui.service
    else
        [[ $action != is-active ]] || action=status
        rc-service x-ui "$action"
    fi
}

systemd_main_pid() {
    local property
    property=$(systemctl show -p MainPID x-ui.service)
    local pid=${property#MainPID=}
    [[ $pid =~ ^[1-9][0-9]*$ ]] || return 1
    printf '%s\n' "$pid"
}

xray_is_running() {
    local parent=$1 task children child
    for task in /proc/"$parent"/task/*/children; do
        [[ -r $task ]] || continue
        children=$(cat "$task" 2>/dev/null) || continue
        for child in $children; do
            if [[ /proc/$child/exe -ef "$bin/$xray_name" ]]; then
                return 0
            fi
        done
    done
    return 1
}

# Download and stage everything before stopping x-ui or changing live files.
work=$(mktemp -d "$main/.fork-update.XXXXXXXX")
url="https://github.com/yuanzc188/3x-ui/releases/download/$tag/$archive"
curl_args=(-q --fail --silent --show-error --location --retry 2 --connect-timeout 15 --proto '=https' --proto-redir '=https')
if [[ -n $proxy ]]; then
    curl_args+=(--proxy "$proxy")
fi
curl "${curl_args[@]}" --retry-max-time 180 --max-time 180 -o "$work/$archive" "$url"
curl "${curl_args[@]}" --retry-max-time 30 --max-time 30 -o "$work/$archive.sha256" "$url.sha256"
read -r checksum _ < "$work/$archive.sha256"
[[ $checksum =~ ^[a-fA-F0-9]{64}$ ]]
printf '%s  %s\n' "$checksum" "$work/$archive" | sha256sum -c -
tar -xzf "$work/$archive" -C "$work"
package="$work/x-ui"
arch=${archive#x-ui-linux-}
arch=${arch%.tar.gz}
[[ -s "$package/x-ui" && -s "$package/x-ui.sh" && -s "$package/bin/xray-linux-$arch" ]]
xray_name="xray-linux-$arch"
case "$arch" in
    armv[567])
        xray_name=xray-linux-arm32
        mv -- "$package/bin/xray-linux-$arch" "$package/bin/xray-linux-arm32"
        if [[ -f "$package/bin/mtg-linux-$arch" ]]; then
            mv -- "$package/bin/mtg-linux-$arch" "$package/bin/mtg-linux-arm"
        fi
        ;;
esac
chmod +x "$package/x-ui" "$package/x-ui.sh" "$package"/bin/xray-linux-*
# Keep the CLI's repository links on the fork as the fork installer does.
sed -i 's#MHSanaei/3x-ui#yuanzc188/3x-ui#g' "$package/x-ui.sh"

sources=("$package/x-ui" "$package/x-ui.sh" "$package/x-ui.sh")
destinations=("$main/x-ui" "$main/x-ui.sh" /usr/bin/x-ui)
for file in "$package"/bin/*; do
    [[ -f "$file" && ! -L "$file" && ${file##*/} != config.json ]] || continue
    sources+=("$file")
    destinations+=("$bin/${file##*/}")
done

mkdir "$work/backup"
for index in "${!destinations[@]}"; do
    target=${destinations[index]}
    if [[ -e "$target" || -L "$target" ]]; then
        cp -a -- "$target" "$work/backup/$index"
    fi
done

# This also ensures an update of a manually started binary cannot replace a
# different service on the same host.
service_op is-active >/dev/null
require_xray=0
if [[ $manager == systemd ]]; then
    old_pid=$(systemd_main_pid)
    [[ /proc/$old_pid/exe -ef "$main/x-ui" ]]
    if xray_is_running "$old_pid"; then
        require_xray=1
    fi
fi
restart_needed=1
service_op stop

# The service has closed SQLite. Include any remaining journal files in the
# snapshot so rollback can restore the schema and the data together.
if [[ -n $db ]]; then
    for suffix in '' -wal -shm -journal; do
        if [[ -e "$db$suffix" ]]; then
            cp -a -- "$db$suffix" "$work/sqlite.db$suffix"
        fi
    done
    db_saved=1
fi

for index in "${!sources[@]}"; do
    target=${destinations[index]}
    temp="$target.fork-update-$run_id"
    if ! cp -p -- "${sources[index]}" "$temp" || ! mv -fT -- "$temp" "$target"; then
        rm -f -- "$temp"
        exit 1
    fi
    installed+=("$index")
done

# Let the service use its own environment, including database settings and
# service overrides, when running the application's startup migrations.
service_op start
sleep 6
for attempt in {1..12}; do
    if service_op is-active; then
        if [[ $manager == openrc ]]; then
            exit 0
        fi
        if new_pid=$(systemd_main_pid) &&
            [[ /proc/$new_pid/exe -ef "$main/x-ui" ]] &&
            { (( ! require_xray )) || xray_is_running "$new_pid"; }; then
            exit 0
        fi
    fi
    sleep 2
done
echo 'Updated panel or its previously running Xray core did not start' >&2
exit 1
