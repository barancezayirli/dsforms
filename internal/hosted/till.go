package hosted

import (
	"context"
	"io"
	"net/http"

	"github.com/barancezayirli/formward/internal/pay"
)

// Till is what the service asks of Stripe. *stripepay.Client is one.
type Till interface {
	Catalogue(ctx context.Context) ([]pay.Product, error)
	News(body io.Reader, signature string) (pay.News, error)
}

// TakeNews answers POST /stripe/news: 200 once the news is noted, and it is then looked at
// beside the answer. What isn't proven is refused, and leaves nothing behind.
func (b *Background) TakeNews(w http.ResponseWriter, r *http.Request) { panic("todo") }

// LookAtStripe reads what is sold where there is a reason to: this program hasn't read it since
// it started, or news came of it since. And it tells whoever runs the service of each mistake
// they weren't told of yet. It does nothing where Stripe isn't set up.
func (b *Background) LookAtStripe(ctx context.Context) { panic("todo") }
