package service

import (
	"fmt"
	"time"

	"github.com/stripe/stripe-go/v86"
	"github.com/stripe/stripe-go/v86/subscription"
)

// Billing são as mudanças de assinatura que, com Stripe, precisam ir para lá
// antes do banco. As assinaturas manuais (criadas pelo painel) não passam aqui.
type Billing interface {
	ChangePrice(subscriptionID, priceID string) error
	Cancel(subscriptionID string, atPeriodEnd bool) error
	ExtendTrial(subscriptionID string, until time.Time) error
}

// StripeBilling usa a chave global do stripe-go (stripe.Key), definida pelo
// serviço do Stripe na inicialização da API.
type StripeBilling struct{}

func (StripeBilling) ChangePrice(subscriptionID, priceID string) error {
	if priceID == "" {
		return fmt.Errorf("o plano não tem preço no Stripe")
	}
	sub, err := subscription.Get(subscriptionID, nil)
	if err != nil {
		return fmt.Errorf("buscando assinatura no Stripe: %w", err)
	}
	if sub.Items == nil || len(sub.Items.Data) == 0 {
		return fmt.Errorf("assinatura do Stripe sem itens")
	}
	params := &stripe.SubscriptionParams{
		Items: []*stripe.SubscriptionItemsParams{{
			ID:    stripe.String(sub.Items.Data[0].ID),
			Price: stripe.String(priceID),
		}},
		ProrationBehavior: stripe.String("create_prorations"),
	}
	if _, err := subscription.Update(subscriptionID, params); err != nil {
		return fmt.Errorf("trocando plano no Stripe: %w", err)
	}
	return nil
}

func (StripeBilling) Cancel(subscriptionID string, atPeriodEnd bool) error {
	if atPeriodEnd {
		if _, err := subscription.Update(subscriptionID, &stripe.SubscriptionParams{
			CancelAtPeriodEnd: stripe.Bool(true),
		}); err != nil {
			return fmt.Errorf("agendando cancelamento no Stripe: %w", err)
		}
		return nil
	}
	if _, err := subscription.Cancel(subscriptionID, &stripe.SubscriptionCancelParams{}); err != nil {
		return fmt.Errorf("cancelando assinatura no Stripe: %w", err)
	}
	return nil
}

func (StripeBilling) ExtendTrial(subscriptionID string, until time.Time) error {
	if _, err := subscription.Update(subscriptionID, &stripe.SubscriptionParams{
		TrialEnd:          stripe.Int64(until.Unix()),
		ProrationBehavior: stripe.String("none"),
	}); err != nil {
		return fmt.Errorf("estendendo período no Stripe: %w", err)
	}
	return nil
}
