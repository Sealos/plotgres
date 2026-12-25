#!/bin/sh
# Prints the licences of Go and of all modules that are in a program, for this GOOS and
# GOARCH. It fails if a module has no licence, or one of a kind that is not known here.
# The image, the archives and the demo use it. web/licences.ts does the same for the web app.
#
# usage: scripts/go-licences.sh [-tags TAGS] PACKAGE
set -eu

root=$(go env GOROOT)
line="================================================================================"
known=$(mktemp)
trap 'rm -f "$known"' EXIT

fail() {
	echo "$1" >&2
	exit 1
}

# Accepts a file whose text is one of the licences that ask only for a copy of it and of
# the file NOTICE. Before you add a kind, look at what it asks for: MPL-2.0, for example,
# wants people to know where the source is.
check() {
	text=$(tr -s '[:space:]' ' ' <"$1")
	case $text in
		*'GNU '*[Gg][Ee][Nn][Ee][Rr][Aa][Ll]' '[Pp]* | *'Commons Clause'* | *'advertising materials'*) ;;
		*'Apache License Version 2.0, January 2004'*) return ;;                                                     # Apache-2.0
		*'Redistribution and use in source and binary forms, with or without modification, are permitted'*) return ;; # BSD
		*'Permission is hereby granted, free of charge, to any person obtaining a copy'*) return ;;                 # MIT
		*'Permission to use, copy, modify, and'*'distribute this software for any purpose with or without fee'*) return ;; # ISC
	esac
	fail "$1 is not one of the licences that scripts/go-licences.sh allows."
}

title() { printf '%s\n%s\n%s\n\n' "$line" "$1" "$line"; }

title "$(go env GOVERSION | sed 's/^go/Go /')"
check "$root/LICENSE"
cat "$root/LICENSE" "$root/PATENTS"
# Parts of other modules that Go has in its library.
for file in "$root"/src/vendor/golang.org/x/*/LICENSE; do
	cmp -s "$file" "$root/LICENSE" || fail "$file is not the licence of Go. Print it too."
done

# Each package with its module. Files with a licence can also be in the folder of a package.
# shellcheck disable=SC2016 # The template has a variable of its own.
packages=$(go list -deps -f '{{if not .Standard}}{{$dir := .Dir}}{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}} {{$dir}}{{end}}{{end}}{{end}}' "$@")
[ -n "$packages" ] || fail "There are no modules in $*."
last=
while read -r path version module folder; do
	if [ "$path" != "$last" ]; then
		last=$path
		printf '\n'
		title "$path $version"
		found=
		for file in "$module"/LICEN[CS]E* "$module"/COPYING*; do
			[ -f "$file" ] || continue
			check "$file"
			cat "$file"
			sha256sum <"$file" >>"$known"
			found=yes
		done
		[ -n "$found" ] || fail "$path $version has no file with its licence."
		for file in "$module"/NOTICE* "$module"/PATENTS*; do
			[ ! -f "$file" ] || { echo && cat "$file"; }
		done
	fi
	while [ "$folder" != "$module" ]; do
		for file in "$folder"/LICEN[CS]E* "$folder"/COPYING* "$folder"/NOTICE*; do
			[ -f "$file" ] || continue
			sum=$(sha256sum <"$file")
			if grep -qxF "$sum" "$known"; then continue; fi
			case $file in */NOTICE*) ;; *) check "$file" ;; esac
			printf '\nIn %s:\n\n' "${folder#"$module"/}"
			cat "$file"
			echo "$sum" >>"$known"
		done
		folder=${folder%/*}
	done
done <<END
$(echo "$packages" | sort)
END

# The fonts of Go are the work of others, and their licence is in a file with another name.
fonts=$(echo "$packages" | awk '$1 == "golang.org/x/image" && $4 ~ "/font/gofont/" { print $3 "/font/gofont/ttfs/README"; exit }')
if [ -n "$fonts" ]; then
	check "$fonts"
	printf '\n'
	title "Go fonts"
	cat "$fonts"
fi
