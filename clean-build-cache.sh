#!/bin/bash
# Removes the Docker build files made since $1 (2026-12-23T13:43:50, UTC). They fill a small disk.
# Docker only lets go of a step once the steps built on it are gone, so it goes round a few times.
made_since() {
    docker buildx du --verbose 2>/dev/null | awk -v since="$1" '/^ID:/ { id = $2 }
        /^Created at:/ { if ($3 "T" substr($4, 1, 8) >= since) print id }'
}
for _ in 1 2 3 4 5; do
    ids=$(made_since "$1")
    [ -n "$ids" ] || break
    for id in $ids; do docker builder prune -af --filter "id=$id" >/dev/null 2>&1; done
done
df -h / | tail -1
