
// package syscalls

// import (
// 	"fmt"

// 	"github.com/sisoputnfrba/tp-golang/kernel/dispositivos"
// )

// // es raro tener que hacer todo eso sin recibir de parámetro el PID
// func IO(nombreIO string, duracionMs int) {
// 	if !dispositivos.Existe(nombreIO) {
// 		fmt.Printf("IO %s no existe. Enviando proceso %d a EXIT.\n", nombreIO, pid)
// 		//aca hay que mandar a exit el proceso
// 		return
// 	}

// 	io := dispositivos.Obtener(nombreIO)

// 	if io.Ocupado {
// 		fmt.Printf("IO %s ocupado. Bloqueando proceso %d.\n", nombreIO, pid)
// 		//aca hay que bloquear el proceso
// 		dispositivos.AgregarABloqueados(nombreIO, pid)
// 	} else {
// 		fmt.Printf("IO %s libre. Enviando proceso %d al módulo.\n", nombreIO, pid)
// 		dispositivos.Ocupar(nombreIO)
// 		//aca hay que enviar el PID y la duracion a IO
// 	}
// }
