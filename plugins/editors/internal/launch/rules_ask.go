package launch

const (
	askFiles = `Set up my own editor in Clubmate, so that "Open in …" opens files in it.

1. If I did not name the editor yet, ask me which one I use.
2. Find the command that opens one file at a line in it: look for the program on this Mac and read its --help. Run nothing that opens a window.
3. Call editors_choose with for "files" and the command. It needs {file} and may use {line}, {col} and {root}. A program that draws in a terminal, such as vi or hx, needs terminal true. Nothing is stored: I get a card and turn the command on myself.
4. When the call is refused, correct the command and call it again.
5. After I press the card, offer one file of this repo with editor_open at some line, and ask me whether it opened at the right place.`

	askReviews = `Set up my own review tool in Clubmate, so that Full diff and the review buttons open it.

1. If I did not name the tool yet, ask me which one I use.
2. Find the command that shows the changes between two commits in it: look for the program on this Mac and read its --help. It runs in a Clubmate terminal, so it must be a console program.
3. Call editors_choose with for "reviews" and the command. Prefer {range}, which holds all the changes, new files too; {base}, {head} and {root} are there as well. Nothing is stored: I get a card and turn the command on myself.
4. When the call is refused, correct the command and call it again.
5. After I press the card, offer one review with editors_review, and ask me whether it shows the changes.`
)

func askText(what string) (title, prompt string) {
	if what == ForReviews {
		return "Set up a review command", askReviews
	}
	return "Set up an editor command", askFiles
}
