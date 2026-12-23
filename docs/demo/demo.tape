# README demo: interactive bffgen init → aggregate endpoint in the config → generate → one request
# that combines three backends. Records the bffgen of this checkout.
#
#   brew install vhs        # once (also installs ttyd; needs ffmpeg)
#   vhs docs/demo/demo.tape # from the repository root; writes docs/demo/demo.gif
#
# backends.js serves users/orders/products on :4001-4003; configure.js points the new project at
# them and adds the "dashboard" aggregate. Port 8080 must be free.

Output docs/demo/demo.gif

Set Shell "bash"
Set FontSize 15
Set Width 1100
Set Height 880
Set Padding 24
Set TypingSpeed 45ms
Set Theme "Catppuccin Mocha"

Hide
Type "export DEMO=$PWD/docs/demo T=$(mktemp -d) && go build -o $T/bin/bffgen ./cmd/bffgen && export PATH=$T/bin:$PATH PS1='$ ' && cd $T && (node $DEMO/backends.js &) && clear" Enter
Sleep 8s
Show

# 1. Create the project: every screen's default (Express, npm, localhost:3000, ...)
Type "bffgen init shop" Sleep 400ms Enter
Sleep 1.5s
Enter Sleep 900ms
Enter Sleep 900ms
Enter Sleep 900ms
Enter Sleep 900ms
Enter Sleep 900ms
Enter Sleep 900ms
Enter Sleep 1.5s
Enter
Hide
Wait@180s /\$$/
Type "cd shop && node $DEMO/configure.js bffgen.config.json && clear" Enter
Sleep 1s
Show

# 2. One aggregate in bffgen.config.json: three backends behind one endpoint
Type "jq '.aggregates[0]' bffgen.config.json" Sleep 400ms Enter
Sleep 3.5s

# 3. Generate the routes, start the BFF, call the aggregate
Type "bffgen generate | head -n 6" Sleep 400ms Enter
Sleep 3s
Hide
Type "(npm run dev >/dev/null 2>&1 &) && sleep 2 && clear" Enter
Sleep 3s
Show
Type "curl -s localhost:8080/api/dashboard/1 | jq" Sleep 400ms Enter
Sleep 6s

Hide
Type "pkill -f 'node --watch src/index.js'; pkill -f 'docs/demo/backends.js'" Enter
