#!/bin/sh
# Fails if the built page needs more than the CSP `default-src 'self'` allows: inline scripts,
# inline styles, style attributes or event-handler attributes in index.html.
# Usage: tools/webcsp.sh web/dist
set -eu
page=${1:?usage: webcsp.sh <dist dir>}/index.html
bad=0
check() { # description, pattern
  if grep -Eqi "$2" "$page"; then echo "FAIL: index.html has $1"; bad=1; fi
}
# a script tag is fine only with a src
if grep -Eoi '<script[^>]*>' "$page" | grep -vqi 'src='; then echo "FAIL: index.html has an inline script"; bad=1; fi
check "an inline <style>" '<style'
check "a style attribute" ' style='
check "an inline event handler" ' on[a-z]+='
[ "$bad" -eq 0 ] && echo "csp: index.html needs nothing beyond default-src 'self'"
exit "$bad"
