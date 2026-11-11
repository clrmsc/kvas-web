package subscription

import "testing"

// Подписка, в которой все страны заведены через один вход, а выбирает
// страну путь внутри ws-соединения. Такую отдаёт, например, directly.chat.
// Идентификаторы вымышленные.
const sharedEntryBody = `
vless://11111111-2222-3333-4444-555555555555@ap5.example.net:443?type=ws&path=/hu/1&host=ap5.example.net&security=tls&sni=ap5.example.net&fp=firefox&alpn=http/1.1#🇭🇺 Hungary - Budapest
vless://11111111-2222-3333-4444-555555555555@ap5.example.net:443?type=ws&path=/ro/2&host=ap5.example.net&security=tls&sni=ap5.example.net&fp=firefox&alpn=http/1.1#🇷🇴 Romania - Bucharest
vless://11111111-2222-3333-4444-555555555555@ap5.example.net:443?type=ws&path=/de/4&host=ap5.example.net&security=tls&sni=ap5.example.net&fp=firefox&alpn=http/1.1#🇩🇪 Germany - Frankfurt
`

// Главное требование к ключу: у обычной подписки он прежний. Иначе при
// обновлении у всех пользователей обнулилась бы история и потерялся бы
// выбранный сервер.
func TestKeyUnchangedForPlainServers(t *testing.T) {
	servers, err := Parse(sampleBody)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range servers {
		if s.Key() != s.Endpoint() {
			t.Errorf("ключ %q у сервера без маршрута, ожидался %q", s.Key(), s.Endpoint())
		}
	}
}

// Та самая поломка: три страны за одним адресом получали один ключ, и
// интерфейс считал их одним сервером.
func TestKeyDistinguishesServersBehindOneEntry(t *testing.T) {
	servers, err := Parse(sharedEntryBody)
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 3 {
		t.Fatalf("разобрано %d серверов, ожидалось 3", len(servers))
	}

	seen := make(map[string]string, len(servers))
	for _, s := range servers {
		if s.Endpoint() != "ap5.example.net:443" {
			t.Fatalf("подготовка теста сломана: адрес %q", s.Endpoint())
		}
		if prev, dup := seen[s.Key()]; dup {
			t.Errorf("серверы %q и %q получили общий ключ %q", prev, s.Name, s.Key())
		}
		seen[s.Key()] = s.Name
	}
}

// Ключ должен переживать перезапуск: он лежит в файле состояния рядом с
// историей, и при каждой загрузке подписки вычисляется заново.
func TestKeyIsStable(t *testing.T) {
	first, err := Parse(sharedEntryBody)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Parse(sharedEntryBody)
	if err != nil {
		t.Fatal(err)
	}
	for i := range first {
		if first[i].Key() != second[i].Key() {
			t.Errorf("ключ %q при повторном разборе стал %q", first[i].Key(), second[i].Key())
		}
	}
}

func TestKeyParts(t *testing.T) {
	cases := []struct {
		name string
		srv  Server
		want string
	}{
		{
			name: "без маршрута — только адрес",
			srv:  Server{Address: "n02.example.net", Port: 1042},
			want: "n02.example.net:1042",
		},
		{
			name: "путь ws",
			srv:  Server{Address: "ap5.example.net", Port: 443, Path: "/hu/1"},
			want: "ap5.example.net:443|/hu/1",
		},
		{
			name: "заголовок Host, повторяющий адрес, ничего не различает",
			srv:  Server{Address: "ap5.example.net", Port: 443, Path: "/hu/1", HostHeader: "ap5.example.net"},
			want: "ap5.example.net:443|/hu/1",
		},
		{
			name: "чужой заголовок Host различает",
			srv:  Server{Address: "ap5.example.net", Port: 443, HostHeader: "hu.example.net"},
			want: "ap5.example.net:443|hu.example.net",
		},
		{
			name: "имя grpc-сервиса",
			srv:  Server{Address: "ap5.example.net", Port: 443, ServiceName: "tunnel-hu"},
			want: "ap5.example.net:443|tunnel-hu",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.srv.Key(); got != c.want {
				t.Errorf("ключ %q, ожидался %q", got, c.want)
			}
		})
	}
}
