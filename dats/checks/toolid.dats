# The cross-build cache-poisoning guard.
#
# cmd/go takes a tool ID from the buildID a tool reports under -V=full. The ID
# names the tool's platform-independent source, so a go command built for
# another host must report the same one.
#
# This was an inline `case` statement in cosmo-ci.yml. It is a property of the
# built command line, so it belongs with the other command-line contracts.

setup:
	- test -x ./bin/go

tests:
	- desc: compile -V=full reports a build ID
	  cmd: './bin/go tool compile -V=full'
	  exit: 0
	  timeout: 2m
	  outputs:
		# The shape cmd/go's parseToolID accepts: a buildID field carrying an
		# ID, not just "compile version go1.x".
		stdout:
			- "buildID="
		"!stdout":
			- "buildID=\n"

	- desc: every fork tool answers -V=full the same way [tool=link]
	  cmd: './bin/go tool link -V=full'
	  exit: 0
	  timeout: 2m
	  outputs:
		stdout:
			- "buildID="

	- desc: every fork tool answers -V=full the same way [tool=asm]
	  cmd: './bin/go tool asm -V=full'
	  exit: 0
	  timeout: 2m
	  outputs:
		stdout:
			- "buildID="

	# A tool ID that follows the host gives each host its own cache keys, and a
	# new ID after each change to one platform's runtime. One ID is safe only
	# when both go commands compile the same archive, so the script holds that too.
	- desc: a go command built for another host reports the same tool IDs and compiles the same archives
	  cmd: dats/checks/toolid-hosts.sh
	  exit: 0
	  timeout: 20m
