// What the friends of the theme Weeb say beside the real texts. One of each list at random.
export const sayings = {
	hello: ['Okaeri, senpai!', 'Tadaa! Your PCs are all here.', 'Flocke desu! Which PC today?', 'Ganbatte, senpai!'],
	images: ['So many shiny ISOs!', 'Gotta boot them all!', 'Kirakira images!'],
	install: ['No USB stick, no cry!', 'One click, senpai!', 'Henshin! New PC, new me.'],
	settings: ['Ooh, buttons!', 'Pick something pretty!', 'Cat approved settings.'],
	docs: ['Reading is a superpower!', 'Flocke takes notes!'],
	booting: ['Nyaa~ your PC is booting!', 'Wake up, little PC!', 'Boot boot, doki doki!'],
	installing: ['Nyaa~ installing!', 'Almost there, ganbatte!', 'Time for tea, senpai.'],
	installed: ['Install complete, senpai!', 'Yatta! It lives!'],
	empty: ['Shhh! Susu is asleep.', 'No PCs yet. Wake one up!'],
	asleep: ['Zzz... this one sleeps...', 'Shhh! It is dreaming.'],
	oops: ['Uwaaa! Senpai, look!', 'Kernel p-p-panic!?', 'Eeeh?! It fell over!'],
	lost: ['Uwaaa! We are lost!', 'Nani?! Nothing here.'],
	login: ['Password, onegai!', 'Secret word, senpai?'],
	setup: ['Hajimemashite! I am Flocke.', 'A new home! Yay!'],
	done: ['Yatta!', 'Sugoi!', 'Nyaa~', 'Done, senpai!']
};
export const say = (what) => sayings[what][Math.floor(Math.random() * sayings[what].length)];
