#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"
command -v go >/dev/null 2>&1 || export PATH="$PATH:/snap/bin"
export GOPRIVATE="${GOPRIVATE:-github.com/tingdahl/*}"

echo "🔍 Checking workspace dependencies consistency..."

# 1. Inspect sibling Go dependencies from go.work (and explicit ../goutils fallback)
SIBLING_PATHS=""
if [ -f "$REPO_ROOT/go.work" ]; then
    SIBLING_PATHS="$(GOWORK="$REPO_ROOT/go.work" go work edit -json | grep '"DiskPath"' | sed -E 's/.*"DiskPath": "([^"]+)".*/\1/' | grep '^\.\.' || true)"
fi

if [ -d "$REPO_ROOT/../goutils" ] && ! echo "$SIBLING_PATHS" | grep -qw "\.\./goutils"; then
    SIBLING_PATHS="$SIBLING_PATHS ../goutils"
fi

for rel_path in $SIBLING_PATHS; do
    target_dir="$REPO_ROOT/$rel_path"
    if [ ! -d "$target_dir" ]; then
        continue
    fi
    if ! git -C "$target_dir" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
        continue
    fi

    repo_name="$(basename "$target_dir")"
    echo "  Checking sibling Go module '$repo_name' ($rel_path)..."

    # Check for uncommitted changes
    if [ -n "$(git -C "$target_dir" status --porcelain 2>/dev/null)" ]; then
        echo ""
        echo "❌ Error: Sibling module '$repo_name' ($rel_path) has uncommitted changes."
        echo "   Commit or stash all changes before pushing kvittoburken."
        exit 1
    fi

    # Check for unpushed commits
    upstream="$(git -C "$target_dir" rev-parse --abbrev-ref '@{u}' 2>/dev/null || true)"
    if [ -z "$upstream" ]; then
        if git -C "$target_dir" rev-parse --verify origin/main >/dev/null 2>&1; then
            upstream="origin/main"
        elif git -C "$target_dir" rev-parse --verify origin/master >/dev/null 2>&1; then
            upstream="origin/master"
        fi
    fi

    if [ -n "$upstream" ]; then
        unpushed="$(git -C "$target_dir" log "$upstream"..HEAD --oneline 2>/dev/null || true)"
        if [ -n "$unpushed" ]; then
            echo ""
            echo "❌ Error: Sibling module '$repo_name' ($rel_path) has unpushed commits relative to $upstream:"
            echo "$unpushed"
            echo ""
            echo "   Push $repo_name to remote before pushing kvittoburken."
            exit 1
        fi
    fi

    # Verify each Go module's pinned version matches local sibling HEAD when GOWORK=off
    mod_path="$(go -C "$target_dir" list -m 2>/dev/null || true)"
    if [ -n "$mod_path" ]; then
        local_head="$(git -C "$target_dir" rev-parse HEAD 2>/dev/null || true)"
        local_short="$(git -C "$target_dir" rev-parse --short=12 HEAD 2>/dev/null || true)"

        for go_mod_dir in server desktop; do
            if [ ! -f "$REPO_ROOT/$go_mod_dir/go.mod" ]; then
                continue
            fi
            mod_ver="$(GOWORK=off go -C "$REPO_ROOT/$go_mod_dir" list -m -f '{{.Version}}' "$mod_path" 2>/dev/null || true)"
            if [ -z "$mod_ver" ]; then
                continue
            fi

            version_hash="${mod_ver##*-}"
            resolved_commit="$(git -C "$target_dir" rev-parse -q --verify "${version_hash}^{commit}" 2>/dev/null || true)"

            if [ -z "$resolved_commit" ] || [ "$resolved_commit" != "$local_head" ]; then
                echo ""
                echo "❌ Error: $go_mod_dir/go.mod is out of sync with local sibling module '$mod_path'."
                echo "   Local $repo_name HEAD: $local_short"
                echo "   $go_mod_dir/go.mod version: $mod_ver"
                echo ""
                echo "   Update $go_mod_dir/go.mod to match by running:"
                echo "     GOPRIVATE=\"github.com/tingdahl/*\" go -C $go_mod_dir get $mod_path@main && go -C $go_mod_dir mod tidy"
                exit 1
            fi
        done
    fi
done

# 2. Check TypeScript sibling dependency (../tsutils) if present
if [ -d "$REPO_ROOT/../tsutils" ] && git -C "$REPO_ROOT/../tsutils" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    target_dir="$REPO_ROOT/../tsutils"
    repo_name="tsutils"
    echo "  Checking sibling TypeScript module '$repo_name' (../tsutils)..."

    if [ -n "$(git -C "$target_dir" status --porcelain 2>/dev/null)" ]; then
        echo ""
        echo "❌ Error: Sibling module '$repo_name' (../tsutils) has uncommitted changes."
        echo "   Commit or stash all changes before pushing kvittoburken."
        exit 1
    fi

    upstream="$(git -C "$target_dir" rev-parse --abbrev-ref '@{u}' 2>/dev/null || true)"
    if [ -z "$upstream" ]; then
        if git -C "$target_dir" rev-parse --verify origin/main >/dev/null 2>&1; then
            upstream="origin/main"
        elif git -C "$target_dir" rev-parse --verify origin/master >/dev/null 2>&1; then
            upstream="origin/master"
        fi
    fi

    if [ -n "$upstream" ]; then
        unpushed="$(git -C "$target_dir" log "$upstream"..HEAD --oneline 2>/dev/null || true)"
        if [ -n "$unpushed" ]; then
            echo ""
            echo "❌ Error: Sibling module '$repo_name' (../tsutils) has unpushed commits relative to $upstream:"
            echo "$unpushed"
            echo ""
            echo "   Push $repo_name to remote before pushing kvittoburken."
            exit 1
        fi
    fi

    pkg_name="$(node -e '
        const fs = require("fs");
        const p = JSON.parse(fs.readFileSync(process.argv[1], "utf8"));
        process.stdout.write(p.name || "");
    ' "$target_dir/package.json" 2>/dev/null || true)"
    if [ -z "$pkg_name" ]; then
        pkg_name="@tingdahl/tsutils"
    fi

    local_head="$(git -C "$target_dir" rev-parse HEAD 2>/dev/null || true)"
    local_short="$(git -C "$target_dir" rev-parse --short=7 HEAD 2>/dev/null || true)"
    local_short12="$(git -C "$target_dir" rev-parse --short=12 HEAD 2>/dev/null || true)"

    lock_file="$REPO_ROOT/client/package-lock.json"
    pkg_json="$REPO_ROOT/client/package.json"

    if [ -f "$lock_file" ]; then
        lock_info="$(node -e '
            const fs = require("fs");
            const [lockPath, pkgJsonPath, pkgName] = process.argv.slice(1);
            const lock = JSON.parse(fs.readFileSync(lockPath, "utf8"));
            const entry = (lock.packages && lock.packages["node_modules/" + pkgName]) || (lock.dependencies && lock.dependencies[pkgName]);
            if (!entry) process.exit(0);
            const resolved = entry.resolved || entry.version || "";
            let spec = "github:tingdahl/tsutils#main";
            if (fs.existsSync(pkgJsonPath)) {
                const pj = JSON.parse(fs.readFileSync(pkgJsonPath, "utf8"));
                spec = (pj.dependencies && pj.dependencies[pkgName]) || (pj.devDependencies && pj.devDependencies[pkgName]) || spec;
            }
            process.stdout.write(resolved + "\n" + spec);
        ' "$lock_file" "$pkg_json" "$pkg_name" 2>/dev/null || true)"

        if [ -n "$lock_info" ]; then
            locked_resolved="$(printf '%s\n' "$lock_info" | sed -n '1p')"
            pkg_spec="$(printf '%s\n' "$lock_info" | sed -n '2p')"

            locked_hash=""
            if echo "$locked_resolved" | grep -q '#'; then
                locked_hash="${locked_resolved##*#}"
            fi

            resolved_commit=""
            if [ -n "$locked_hash" ]; then
                resolved_commit="$(git -C "$target_dir" rev-parse -q --verify "${locked_hash}^{commit}" 2>/dev/null || true)"
            fi

            spec_out_of_sync=false
            if echo "$pkg_spec" | grep -q '#'; then
                spec_frag="${pkg_spec##*#}"
                if echo "$spec_frag" | grep -Eq '^[0-9a-f]{7,40}$'; then
                    spec_commit="$(git -C "$target_dir" rev-parse -q --verify "${spec_frag}^{commit}" 2>/dev/null || true)"
                    if [ -z "$spec_commit" ] || [ "$spec_commit" != "$local_head" ]; then
                        spec_out_of_sync=true
                    fi
                fi
            fi

            if [ -z "$resolved_commit" ] || [ "$resolved_commit" != "$local_head" ] || [ "$spec_out_of_sync" = "true" ]; then
                fix_spec="$pkg_spec"
                if echo "$pkg_spec" | grep -Eq '#[0-9a-f]{7,40}$'; then
                    fix_spec="${pkg_spec%#*}#$local_short"
                fi
                echo ""
                echo "❌ Error: client/package-lock.json or client/package.json is out of sync with local sibling module '$pkg_name'."
                echo "   Local $repo_name HEAD:            $local_short12"
                echo "   client/package.json spec:       $pkg_spec"
                echo "   client/package-lock.json pin:   ${locked_resolved:-<none>}"
                echo ""
                echo "   Update client dependencies to match by running:"
                echo "     npm --prefix client install \"$pkg_name@$fix_spec\""
                exit 1
            fi

            if [ -L "$REPO_ROOT/client/node_modules/$pkg_name" ]; then
                echo ""
                echo "❌ Error: client/node_modules/$pkg_name is a symlink instead of a hermetic install."
                echo "   Reinstall from the lockfile so local edits cannot mask lockfile drift:"
                echo "     npm --prefix client ci"
                exit 1
            fi
        fi
    fi
fi

# 3. Run hermetic Go test verification (GOWORK=off matches CI)
echo "🔒 Verifying hermetic Go builds and tests (GOWORK=off)..."
GOWORK=off go -C "$REPO_ROOT/server" test -count=1 ./...
GOWORK=off go -C "$REPO_ROOT/server" test -tags testendpoints -count=1 ./app/...
GOWORK=off CGO_ENABLED=0 go -C "$REPO_ROOT/desktop" test -count=1 ./...

echo "✓ Workspace consistency and hermetic Go checks passed."
