package launch

import (
	"context"
	"errors"

	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/links"
)

var errNoList = errors.New("No editor can show a list of places. Name them in your reply.")

func (s *Service) Locations(ctx context.Context, in Locations) (Reply, error) {
	if err := validPlaces(in.Title, in.Items); err != nil {
		return Reply{}, err
	}
	t, reviews, nvim, err := s.targets(ctx)
	if err != nil {
		return Reply{}, err
	}
	on := nvim.lists(t, reviews)
	root, err := s.ports.Workspaces.Locate(ctx, in.Workspace, in.Items[0].Path)
	if err != nil {
		return Reply{}, err
	}
	_, linked := s.linkOf(t, root, contract.EditorCanLocations)
	may := mayLaunch(in.Who, in.From, false)
	if !on && (!linked || may == refuse) || may == offer && !linked && !nvim.found {
		return Reply{}, errNoList
	}
	if may == offer {
		return s.offerLocations(ctx, in)
	}
	in.Title, in.Items = capFiles(in.Title, in.Items)
	if linked && may == start {
		list := links.List{Title: in.Title, Items: in.Items}
		err := s.callLinked(ctx, t, root, contract.EditorCanLocations, contract.EditorLocations, list)
		if errors.Is(err, links.ErrWorking) {
			return Reply{Note: t.Name + " is still opening the list."}, nil
		}
		if err == nil || !on {
			return Reply{}, err
		}
	}
	return Reply{}, s.nvimLocations(ctx, in, may == start)
}
