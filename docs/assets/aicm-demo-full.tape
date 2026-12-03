Output aicm-demo-full.mp4
Output aicm-demo-full.gif

Set Shell "bash"
Set FontSize 14
Set Width 1200
Set Height 760
Set Padding 14
Set Theme "Catppuccin Mocha"
Set TypingSpeed 25ms
Set Framerate 30
Set CursorBlink false

Hide
Set TypingSpeed 5ms
# aicm must be on PATH: use the build from this repository
# (the recording used aicm 0.3.1-12-g682edec)
Enter
Type "export PS1='$ '"
Enter
Type "clear"
Enter
Sleep 700ms
Show
Set TypingSpeed 25ms

# 1. which build is running
Type "aicm version | head -1"
Enter
Sleep 1200ms

# 2. init: config + first question set (no key prompts: keys live in .env)
Type "aicm init --no-dotenv"
Enter
Sleep 900ms
Type "example-wiki"
Enter
Sleep 350ms
Type "example-wiki.test"
Enter
Sleep 350ms
Type "Example Wiki"
Enter
Sleep 350ms
Enter
Sleep 350ms
Type "Example Wiki"
Enter
Sleep 350ms
Enter
Sleep 350ms
Enter
Sleep 350ms
Type "What is Example Wiki?"
Enter
Sleep 450ms
Enter
Sleep 450ms
Type "How do I add a page?"
Enter
Sleep 450ms
Type "usage"
Enter
Sleep 450ms
Enter
Sleep 1200ms

# 3. the recorded question set
Type "aicm questions list"
Enter
Sleep 1200ms

# 4. plan only: no network, no cost
Type "aicm run --provider openai --model gpt-6.1-sol --repeat 1 --stage smoke --dry-run"
Enter
Sleep 1500ms

# 5. the same run, live (operator confirms at the prompt)
Type "aicm run --provider openai --model gpt-6.1-sol --repeat 1 --stage smoke"
Enter
Sleep 1200ms
Type "y"
Enter
Sleep 13000ms

# 6. candidate publication destinations
Type "cat destinations.toml >> aicm.toml"
Enter
Sleep 500ms
Type "tail -12 aicm.toml"
Enter
Sleep 1800ms

# 7. report
Type "aicm report --period 30d"
Enter
Sleep 1200ms
Type "REPORT=$(ls -t reports/*.md | head -1)"
Enter
Sleep 500ms
Type "sed -n '1,9p' $REPORT"
Enter
Sleep 2500ms
Type "grep -A6 '| 掲載先 | 設定ホスト |' $REPORT"
Enter
Sleep 3000ms

# 7b. say plainly what the zeros mean
Type "echo '# example-wiki.test is fictional: 0.0% is what a site with no citations looks like'"
Enter
Sleep 1500ms

# 8. database self-check
Type "aicm verify"
Enter
Sleep 1500ms
