// todo lo relacionado al estado de los IO
// package dispositivos

// import (
// 	"fmt"
// 	"sync"
// )

// type DispositivoIO struct {
// 	Nombre         string
// 	IP             string
// 	Puerto         int
// 	Ocupado        bool
// 	ColaBloqueados []ProcesoIo // Lista de Procesos bloqueados esperando este IO
// }

// type ProcesoIo struct {
// 	PID      int `json:"pid"`
// 	Duracion int `json:"duracion"`
// }

// var (
// 	modulosIO = make(map[string]*DispositivoIO)
// 	mutex     sync.Mutex
// )

// // agrega o actualiza un módulo IO conectado
// func RegistrarModulo(nombre, ip string, puerto int) {
// 	mutex.Lock()
// 	defer mutex.Unlock()

// 	modulosIO[nombre] = &DispositivoIO{
// 		Nombre:         nombre,
// 		IP:             ip,
// 		Puerto:         puerto,
// 		Ocupado:        false,
// 		ColaBloqueados: []ProcesoIo{},
// 	}

// 	fmt.Printf("Dispositivo IO registrado: %s (%s:%d)\n", nombre, ip, puerto)
// }

// // verifica si un módulo IO está registrado
// func Existe(nombre string) bool {
// 	mutex.Lock()
// 	defer mutex.Unlock()
// 	_, ok := modulosIO[nombre]
// 	return ok
// }

// // devuelve el puntero al DispositivoIO correspondiente
// func Obtener(nombre string) *DispositivoIO {
// 	mutex.Lock()
// 	defer mutex.Unlock()
// 	return modulosIO[nombre]
// }

// // marca el IO como ocupado
// func Ocupar(nombre string) {
// 	mutex.Lock()
// 	defer mutex.Unlock()
// 	if io, ok := modulosIO[nombre]; ok {
// 		io.Ocupado = true
// 	}
// }

// // marca el IO como libre
// func Liberar(nombre string) {
// 	mutex.Lock()
// 	defer mutex.Unlock()
// 	if io, ok := modulosIO[nombre]; ok {
// 		io.Ocupado = false
// 	}
// }

// // agrega a la cola del IO correspondiente
// func AgregarABloqueados(nombre string, proceso ProcesoIo) {
// 	mutex.Lock()
// 	defer mutex.Unlock()
// 	if io, ok := modulosIO[nombre]; ok {
// 		io.ColaBloqueados = append(io.ColaBloqueados, proceso)
// 	}
// }

// func ObtenerSiguienteBloqueado(nombre string) *ProcesoIo {
// 	mutex.Lock()
// 	defer mutex.Unlock()
// 	if io, ok := modulosIO[nombre]; ok && len(io.ColaBloqueados) > 0 {
// 		proceso := io.ColaBloqueados[0]
// 		io.ColaBloqueados = io.ColaBloqueados[1:]
// 		return &proceso
// 	}
// 	return nil
// 