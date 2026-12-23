package api

import (
	"fmt"

	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/postcard"
)

/*
	rust (api/rpc/wire/src/payload.rs)
	pub struct ValidatorLocationView {
		pub account_address: Address,
		pub country: Option<String>,
		pub city: Option<String>,
		pub latitude: Option<f64>,
		pub longitude: Option<f64>,
	}
*/

// ValidatorLocationView is one item of the validator_locations (method 300)
// response: a validator account address plus its GeoIP-derived country, city
// and map coordinates. IP addresses are intentionally not part of the wire
// type; each Option field is nil when GeoIP has no data for that validator.
type ValidatorLocationView struct {
	AccountAddress crypto.Address
	Country        *string
	City           *string
	Latitude       *float64
	Longitude      *float64
}

func (v *ValidatorLocationView) MarshalPostcard(s *postcard.Serializer) error {
	if err := v.AccountAddress.MarshalPostcard(s); err != nil {
		return fmt.Errorf("failed to serialize AccountAddress: %w", err)
	}

	if err := postcard.SerializeOption(s, v.Country, func(se *postcard.Serializer, country string) error {
		return se.SerializeStr(country)
	}); err != nil {
		return fmt.Errorf("failed to serialize Country: %w", err)
	}

	if err := postcard.SerializeOption(s, v.City, func(se *postcard.Serializer, city string) error {
		return se.SerializeStr(city)
	}); err != nil {
		return fmt.Errorf("failed to serialize City: %w", err)
	}

	if err := postcard.SerializeOption(s, v.Latitude, func(se *postcard.Serializer, latitude float64) error {
		return se.SerializeF64(latitude)
	}); err != nil {
		return fmt.Errorf("failed to serialize Latitude: %w", err)
	}

	if err := postcard.SerializeOption(s, v.Longitude, func(se *postcard.Serializer, longitude float64) error {
		return se.SerializeF64(longitude)
	}); err != nil {
		return fmt.Errorf("failed to serialize Longitude: %w", err)
	}

	return nil
}

func (v *ValidatorLocationView) UnmarshalPostcard(d *postcard.Deserializer) error {
	if err := v.AccountAddress.UnmarshalPostcard(d); err != nil {
		return fmt.Errorf("failed to deserialize AccountAddress: %w", err)
	}

	country, err := postcard.DeserializeOption(d, func(se *postcard.Deserializer) (string, error) {
		return se.DeserializeStr()
	})
	if err != nil {
		return fmt.Errorf("failed to deserialize Country: %w", err)
	}
	v.Country = country

	city, err := postcard.DeserializeOption(d, func(se *postcard.Deserializer) (string, error) {
		return se.DeserializeStr()
	})
	if err != nil {
		return fmt.Errorf("failed to deserialize City: %w", err)
	}
	v.City = city

	latitude, err := postcard.DeserializeOption(d, func(se *postcard.Deserializer) (float64, error) {
		return se.DeserializeF64()
	})
	if err != nil {
		return fmt.Errorf("failed to deserialize Latitude: %w", err)
	}
	v.Latitude = latitude

	longitude, err := postcard.DeserializeOption(d, func(se *postcard.Deserializer) (float64, error) {
		return se.DeserializeF64()
	})
	if err != nil {
		return fmt.Errorf("failed to deserialize Longitude: %w", err)
	}
	v.Longitude = longitude

	return nil
}
