package launch

import (
	"cmp"
	"context"
	"errors"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/editorapi"
)

var (
	errFor         = errors.New("for: want files or reviews")
	errOneOfTwo    = errors.New("Give editor or command, one of the two.")
	errTerminalFor = errors.New("terminal is only for a file command.")
	errUserChooses = errors.New("only the user chooses an editor")
	errUserAsks    = errors.New("only the user can ask an agent for a command")
	errNoWorkspace = errors.New("Open a workspace first: the agent works in it.")
)

func (s *Service) Choose(ctx context.Context, in Choose) (Chosen, error) {
	in.For = cmp.Or(in.For, ForFiles)
	if in.For != ForFiles && in.For != ForReviews {
		return Chosen{}, errFor
	}
	may := mayChoose(in.Who)
	if may == refuse {
		return Chosen{}, errUserChooses
	}
	wanted, name, err := s.wanted(ctx, in)
	if err != nil {
		return Chosen{}, err
	}
	if may != offer {
		return Chosen{Name: name}, s.changed(ctx, in.For, func(c choosing) (choosing, error) {
			if wanted.Command == "" {
				return c.pick(wanted.Editor), nil
			}
			return use(wanted.Command, wanted.Terminal), nil
		})
	}
	return Chosen{Offered: true, Name: name}, s.ports.Offers.Post(ctx, in.Workspace, contract.OfferRequest{
		Session: in.Who.Caller, Tool: contract.OfferEditor, Label: "Open " + in.For + " in " + name,
		Args: contract.OfferArgs{
			For: in.For, Editor: wanted.Editor, Command: wanted.Command, InTerminal: wanted.Terminal, Name: name,
			ComparesItself: in.For == ForReviews && wanted.Command != "" && asStored(wanted.Command).comparesItself(),
		},
	})
}

func (s *Service) wanted(ctx context.Context, in Choose) (Choice, string, error) {
	switch {
	case (in.Editor == "") == (in.Command == ""):
		return Choice{}, "", errOneOfTwo
	case in.Terminal != nil && (in.For == ForReviews || in.Command == ""):
		return Choice{}, "", errTerminalFor
	case in.Command != "":
		return s.wantedCommand(in)
	}
	return s.wantedEditor(ctx, in)
}

func (s *Service) wantedCommand(in Choose) (Choice, string, error) {
	c, _, refused := s.check(in.For, in.Command)
	if refused != nil {
		return Choice{}, "", refused
	}
	out := Choice{Command: in.Command, Terminal: in.For == ForFiles && c.consoleEditor() != ""}
	if in.Terminal != nil {
		out.Terminal = *in.Terminal
	}
	if in.For == ForFiles && !out.Terminal && c.consoleEditor() != "" && in.Who.Caller != "" {
		return Choice{}, "", &Refusal{c.consoleEditor() + " needs a terminal.", "Leave terminal out or set it to true."}
	}
	return out, c.name(), nil
}

func (s *Service) wantedEditor(ctx context.Context, in Choose) (Choice, string, error) {
	if isNeovim(in.Editor) {
		on, err := s.ports.Hosted.On(ctx)
		if err == nil && !on {
			err = errors.New(editorapi.NeovimOff)
		}
		return Choice{Editor: editorapi.NeovimID}, editorapi.NeovimName, err
	}
	if in.For == ForReviews {
		return Choice{}, "", neovimOnly()
	}
	k, ok := knownBy(in.Editor)
	if !ok {
		return Choice{}, "", unknownEditor(in.Editor)
	}
	if s.findKnown(k) == "" {
		return Choice{}, "", errors.New(editorapi.Missing(k.name))
	}
	return Choice{Editor: k.id}, k.name, nil
}

func (s *Service) AskAgent(ctx context.Context, who Who, workspace, what string) error {
	what = cmp.Or(what, ForFiles)
	if what != ForFiles && what != ForReviews {
		return errFor
	}
	if !who.User {
		return errUserAsks
	}
	if workspace == "" {
		return errNoWorkspace
	}
	title, prompt := askText(what)
	return s.ports.Agents.Ask(ctx, workspace, title, prompt)
}

func (s *Service) AskAgentAt(ctx context.Context, front, what string) error {
	if err := s.AskAgent(ctx, Who{User: true}, front, what); err != nil {
		return err
	}
	return s.ports.Workspaces.Show(ctx, front)
}
