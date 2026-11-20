package main

import (
	"fmt"

	"github.com/go-gl/glfw/v3.3/glfw"
)

func main() {
	if err := glfw.Init(); err != nil {
		fmt.Println("glfw init failed:", err)
		return
	}
	defer glfw.Terminate()
	found := false
	for j := glfw.Joystick1; j <= glfw.JoystickLast; j++ {
		if !j.Present() {
			continue
		}
		found = true
		fmt.Printf("joystick %d: name=%q guid=%q gamepad=%v\n", int(j), j.GetName(), j.GetGUID(), j.IsGamepad())
		fmt.Printf("  raw axes: %v\n", j.GetAxes())
		fmt.Printf("  raw buttons: %v\n", j.GetButtons())
		if j.IsGamepad() {
			st := j.GetGamepadState()
			fmt.Printf("  gamepad axes: %v\n", st.Axes)
			fmt.Printf("  gamepad buttons: %v\n", st.Buttons)
			fmt.Printf("  AxisLeftTrigger=%v AxisRightTrigger=%v (index %d/%d)\n",
				st.Axes[glfw.AxisLeftTrigger], st.Axes[glfw.AxisRightTrigger],
				glfw.AxisLeftTrigger, glfw.AxisRightTrigger)
		}
	}
	if !found {
		fmt.Println("no joysticks present (glfw sees none)")
	}
}
