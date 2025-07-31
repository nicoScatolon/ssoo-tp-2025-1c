package main

import (
	"log"
	"net/http"
	"os"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/cpu/utils"
)

func main() {
	// Verificar que se haya pasado el identificador como argumento obligatorio
	if len(os.Args) < 2 {
		log.Fatalln("Debe indicar un Identificador CPU.")
	}
	identificadorCPU := os.Args[1]
	//Verificar que se paso el nombre del config como argumento
	if len(os.Args) < 3 {
		log.Fatalln("Debe indicar un archivo Config. Opciones: (cp/mp-lp/swap/cache/tlb/estabilidad)")
	}
	nombreConfig := os.Args[1]

	utils.IniciarConfiguracionCPU(identificadorCPU, nombreConfig)

	puerto := globals.ConfigCPU.PuertoCPU

	log.Println("CPU iniciado")

	mux := http.NewServeMux()

	mux.HandleFunc("/dispatch", utils.HandleDispatch)
	mux.HandleFunc("/continuar", utils.HandleContinuar)
	mux.HandleFunc("/check-interrupt", utils.HandleInterrupt)

	utils.RealizarHandshake(identificadorCPU)

	utils.LevantarServidorHTTP(puerto, mux)
}
