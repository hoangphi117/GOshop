package flashsale

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFlashSaleKeysAndMeta(t *testing.T) {
	prod := "11111111-1111-1111-1111-111111111111"
	variant := "22222222-2222-2222-2222-222222222222"
	sale := "33333333-3333-3333-3333-333333333333"
	user := "44444444-4444-4444-4444-444444444444"
	order := "55555555-5555-5555-5555-555555555555"

	assert.Equal(t, prod, ItemKey(prod, ""))
	assert.Equal(t, prod+":"+variant, ItemKey(prod, variant))
	assert.Equal(t, "fs:item:"+prod, KeyItem(prod, ""))
	assert.Equal(t, "fs:item:"+prod+":"+variant, KeyItem(prod, variant))
	assert.Equal(t, "fs:stock:"+sale+":"+prod, KeyStock(sale, prod))
	assert.Equal(t, "fs:user:"+sale+":"+prod+":"+user, KeyUser(sale, prod, user))
	assert.Equal(t, "fs:resv:"+order+":"+prod, KeyReservation(order, prod))
	assert.Equal(t, "fs:order_resvs:"+order, KeyOrderReservations(order))

	meta := ItemMeta{
		SaleUUID:  sale,
		ItemKey:   ItemKey(prod, variant),
		Price:     199000.50,
		Limit:     2,
		StartUnix: 1700000000,
		EndUnix:   1700003600,
	}
	raw := meta.ToRedisHash()
	strMap := make(map[string]string, len(raw))
	for k, v := range raw {
		strMap[k] = v.(string)
	}
	parsed, err := ParseItemMeta(strMap)
	require.NoError(t, err)
	assert.Equal(t, meta, parsed)
}
